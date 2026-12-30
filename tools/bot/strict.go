package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"sync"

	"github.com/df-mc/dragonfly/server/world"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/login"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

var (
	serverPackets = packet.NewServerPool()
	complained    sync.Map
	checked       sync.Map
)

// strict checks a packet the way the real game does, which leaves at the first one it cannot read:
// the fields must take up all bytes, and writing them again must give the same size. The library
// itself lets much of that pass. Kinds of packets that were seen go to the file in BOT_SEEN.
func strict(id uint32, payload []byte) {
	f, ok := serverPackets[id]
	if !ok {
		return
	}
	pk := f()
	problem := ""
	func() {
		defer func() {
			if e := recover(); e != nil {
				problem = fmt.Sprint("cannot be read: ", e)
			}
		}()
		r := bytes.NewBuffer(bytes.Clone(payload))
		pk.Marshal(protocol.NewReader(r, 0, false))
		if r.Len() > 0 {
			problem = fmt.Sprint(r.Len(), " bytes too many")
			return
		}
		var w bytes.Buffer
		pk.Marshal(protocol.NewWriter(&w, shieldID))
		if w.Len() != len(payload) {
			problem = fmt.Sprint(len(payload), " bytes, but should be ", w.Len())
		}
	}()
	if _, seen := checked.LoadOrStore(id, true); !seen {
		if path := os.Getenv("BOT_SEEN"); path != "" {
			if out, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
				fmt.Fprintf(out, "%T\n", pk)
				_ = out.Close()
			}
		}
	}
	if problem != "" {
		if _, before := complained.LoadOrStore(id, true); !before {
			check(fmt.Sprintf("%T is well-formed", pk), false, problem)
		}
	}
}

// persona is the skin of a player who used the character creator, which most have.
func persona(d *login.ClientData) {
	picture := func(w, h int) string { return base64.StdEncoding.EncodeToString(make([]byte, w*h*4)) }
	d.PersonaSkin, d.ArmSize, d.SkinColour = true, "slim", "#ffb37b62"
	d.SkinID = "persona-7b1a2c3d4e5f6071-3"
	d.SkinImageWidth, d.SkinImageHeight, d.SkinData = 256, 256, picture(256, 256)
	d.SkinResourcePatch = base64.StdEncoding.EncodeToString([]byte(`{"geometry":{"animated_face":"geometry.animated_face_persona_7b1a_3","default":"geometry.persona_7b1a_3"}}`))
	d.SkinGeometry = base64.StdEncoding.EncodeToString([]byte(`{"format_version":"1.12.0","minecraft:geometry":[]}`))
	d.SkinGeometryVersion = base64.StdEncoding.EncodeToString([]byte("0.0.0"))
	d.AnimatedImageData = []login.SkinAnimation{{Frames: 2, Image: picture(32, 64), ImageWidth: 32, ImageHeight: 64, Type: 1, AnimationExpression: 1}}
	d.PersonaPieces = []login.PersonaPiece{{Default: true, PackID: "a4b2bd5d-9b8b-4a0b-9d5c-8a9f1d1c3d11", PieceID: "a4b2bd5d-9b8b-4a0b-9d5c-8a9f1d1c3d11", PieceType: "persona_skeleton"}}
	d.PieceTintColours = []login.PersonaPieceTintColour{{Colours: [4]string{"#ffa12722", "#ff2f1f0f", "#ff3aafd9", "#0"}, PieceType: "persona_eyes"}}
}

// shieldID is the number of shields, which have more data than other items.
var shieldID, _, _ = world.ItemRuntimeID(shield{})

type shield struct{}

func (shield) EncodeItem() (string, int16) { return "minecraft:shield", 0 }
