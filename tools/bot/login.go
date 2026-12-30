package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	mathrand "math/rand/v2"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/df-mc/go-nethernet"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/sandertv/gophertunnel/minecraft"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	issuer   = "https://authorization.franchise.minecraft-services.net/"
	audience = "api://auth-minecraft-services/multiplayer"
)

// issuerKey signs the tokens of the bots in place of Microsoft. A server with online-mode on trusts
// it when REDBACK_TEST_KEYS names the file with its public half. Without a key, bots join offline.
var issuerKey *rsa.PrivateKey

// useKey reads the key from the file in BOT_KEY.
func useKey() error {
	path := os.Getenv("BOT_KEY")
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var k jose.JSONWebKey
	if err := json.Unmarshal(b, &k); err != nil {
		return err
	}
	issuerKey = k.Key.(*rsa.PrivateKey)
	return nil
}

// makeKeys writes a new key pair: the private half to path, what the server needs to path.public.
func makeKeys(path string) error {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	private, _ := json.Marshal(jose.JSONWebKey{Key: key, KeyID: "test", Use: "sig", Algorithm: "RS256"})
	public, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Use: "sig", Algorithm: "RS256"}}})
	if err := os.WriteFile(path, private, 0600); err != nil {
		return err
	}
	return os.WriteFile(path+".public", public, 0644)
}

// papers describes what a client presents. The zero value of a field means what an honest one does.
type papers struct {
	signer                        crypto.Signer
	algorithm                     jose.SignatureAlgorithm
	keyID, issuer, audience, xuid string
	from, until                   time.Duration
	// other makes the login use another key than the connection, like a login that was passed on.
	other bool
	// anonymous leaves out the proof of who opens the connection.
	anonymous bool
	// change edits the login request before it is sent.
	change func(token, data string) (string, string)
}

func or[T comparable](v, other T) T {
	var zero T
	if v == zero {
		return other
	}
	return v
}

// token issues a token for the owner of key.
func (p papers) token(name string, key *ecdsa.PublicKey) string {
	var signer crypto.Signer = issuerKey
	if p.signer != nil {
		signer = p.signer
	}
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: or(p.algorithm, jose.RS256), Key: jose.JSONWebKey{Key: signer, KeyID: or(p.keyID, "test")}}, nil)
	if err != nil {
		panic(err)
	}
	now := time.Now()
	t, err := jwt.Signed(s).Claims(map[string]any{
		"iss": or(p.issuer, issuer), "aud": or(p.audience, audience),
		"nbf": now.Add(or(p.from, -time.Minute)).Unix(), "exp": now.Add(or(p.until, time.Hour)).Unix(),
		"xid": or(p.xuid, xuidOf(name)), "xname": name, "cpk": login.MarshalPublicKey(key),
	}).Serialize()
	if err != nil {
		panic(err)
	}
	return t
}

func xuidOf(name string) string {
	n := uint64(2535400000000000)
	for _, c := range name {
		n = n*31%1000000000000 + uint64(c) + 2535400000000000
	}
	return fmt.Sprint(n)
}

// signedNetwork opens connections with a proof of the client's key and remembers that key.
type signedNetwork struct {
	minecraft.NetherNet
	papers papers
	name   string
	key    *ecdsa.PrivateKey
}

func (n *signedNetwork) DialContextIdentity(ctx context.Context, address, _ string, key *ecdsa.PrivateKey) (net.Conn, error) {
	n.key = key
	if !n.papers.anonymous {
		n.NetherNet.Dialer.Identity = &nethernet.Identity{PrivateKey: key, Token: n.papers.token(n.name, &key.PublicKey), Domain: issuer}
	}
	return n.NetherNet.DialContext(ctx, address)
}

// signedProtocol replaces the offline login that the library makes.
type signedProtocol struct {
	minecraft.Protocol
	network *signedNetwork
}

func (p signedProtocol) ConvertFromLatest(pk packet.Packet, conn *minecraft.Conn) []packet.Packet {
	if l, ok := pk.(*packet.Login); ok {
		n := p.network
		key := n.key
		if n.papers.other {
			key, _ = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
		}
		token, data := n.papers.token(n.name, &key.PublicKey), signData(l.ConnectionRequest, key)
		if n.papers.change != nil {
			token, data = n.papers.change(token, data)
		}
		identity, _ := json.Marshal(map[string]any{"AuthenticationType": 0, "Certificate": `{"chain":[""]}`, "Token": token})
		pk = &packet.Login{ClientProtocol: l.ClientProtocol, ConnectionRequest: join2(identity, []byte(data))}
	}
	return p.Protocol.ConvertFromLatest(pk, conn)
}

func join2(a, b []byte) []byte {
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(a)))
	out = append(out, a...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(b)))
	return append(out, b...)
}

// signData takes the client data out of a login request and signs it with key.
func signData(request []byte, key *ecdsa.PrivateKey) string {
	r := bytes.NewReader(request)
	var n uint32
	_ = binary.Read(r, binary.LittleEndian, &n)
	parts := strings.Split(string(request[n+8:]), ".")
	claims, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		panic(err)
	}
	s, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES384, Key: key}, nil)
	o, err := s.Sign(claims)
	if err != nil {
		panic(err)
	}
	t, _ := o.CompactSerialize()
	return t
}

// logins checks who gets into a server with online-mode on.
func logins(addr string) {
	refused := func(what, reason string, p papers) {
		b, err := joinWith(addr, "Mallory", p)
		check("refused: "+what, err != nil && strings.Contains(err.Error(), reason), err)
		if b != nil {
			_ = b.conn.Close()
		}
	}
	const account, elsewhere, connection, expired, later = "Microsoft account", "does not belong", "503", "expired", "right now"

	a, err := joinWith(addr, "Alice", papers{})
	check("a genuine login", err == nil, err)
	if err != nil {
		return
	}
	own, _ := rsa.GenerateKey(rand.Reader, 2048)
	curve, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	refused("signed by somebody else", account, papers{signer: own})
	refused("signed by the player", account, papers{signer: curve, algorithm: jose.ES384})
	refused("RSA with another scheme", account, papers{algorithm: jose.PS256})
	refused("an unknown key", later, papers{signer: own, keyID: "other"})
	refused("another issuer", account, papers{issuer: "https://example.com/"})
	refused("a token for something else", account, papers{audience: "api://something-else"})
	refused("an old token", expired, papers{from: -3 * time.Hour, until: -time.Hour})
	refused("a token from the future", expired, papers{from: time.Hour, until: 2 * time.Hour})
	refused("a login that was passed on", elsewhere, papers{other: true})
	refused("a connection without a proof", connection, papers{anonymous: true})
	refused("a strange XUID", "could not read", papers{xuid: "12a"})
	refused("no signature", account, papers{change: func(t, d string) (string, string) { return t[:strings.LastIndex(t, ".")+1], d }})
	refused("no token", account, papers{change: func(t, d string) (string, string) { return "", d }})
	refused("the algorithm none", account, papers{change: func(t, d string) (string, string) {
		return base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"test"}`)) + t[strings.Index(t, "."):strings.LastIndex(t, ".")+1], d
	}})
	edit := func(t, old, new string) string {
		p := strings.Split(t, ".")
		c, _ := base64.RawURLEncoding.DecodeString(p[1])
		p[1] = base64.RawURLEncoding.EncodeToString(bytes.Replace(c, []byte(old), []byte(new), 1))
		return strings.Join(p, ".")
	}
	refused("a changed name", account, papers{change: func(t, d string) (string, string) { return edit(t, "Mallory", "Alice"), d }})
	refused("changed client data", elsewhere, papers{change: func(t, d string) (string, string) { return t, edit(d, `"SkinId":"`, `"SkinId":"x`) }})
	refused("client data of somebody else", elsewhere, papers{change: func(t, d string) (string, string) {
		p := strings.Split(d, ".")
		c, _ := base64.RawURLEncoding.DecodeString(p[1])
		s, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES384, Key: curve}, nil)
		o, _ := s.Sign(c)
		d, _ = o.CompactSerialize()
		return t, d
	}})
	var wg sync.WaitGroup
	limit := make(chan struct{}, 8)
	var entered atomic.Int32
	for i := range 80 {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			r := mathrand.New(mathrand.NewPCG(uint64(i), 11))
			damage := func(s string) string {
				b := []byte(s)
				for range 1 + r.IntN(3) {
					b[r.IntN(len(b))] = "AZaz09-_.={}\"\\"[r.IntN(14)]
				}
				if r.IntN(4) == 0 {
					b = b[:r.IntN(len(b))]
				}
				return string(b)
			}
			b, err := joinWith(addr, "Mallory", papers{change: func(t, d string) (string, string) {
				if i%2 == 0 {
					return damage(t), d
				}
				// Always hit the part that is signed.
				at := strings.LastIndex(d, ".")
				return t, "x" + damage(d[:at]) + d[at:]
			}})
			if err == nil {
				entered.Add(1)
				_ = b.conn.Close()
			}
		})
	}
	wg.Wait()
	// A change can be undone by the next one or hit the unused last bits of a signature, but rarely.
	check("damaged logins", entered.Load() <= 2, entered.Load(), "entered")
	check("Alice was not disturbed", see(a, func() bool { return a.err == nil && len(a.listed) == 1 }), a.err)
	again, err := joinWith(addr, "Alice", papers{})
	check("the same account replaces its old connection", err == nil && a.until(func() bool { return a.err != nil }), err)
	if err == nil {
		_ = again.conn.Close()
	}
}
