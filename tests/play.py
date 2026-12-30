"""Runs servers side by side, each in a temporary folder, and lets simulated players test them."""
import atexit, base64, concurrent.futures, http.client, json, os, random, shutil, signal, subprocess, sys, tempfile, time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
KEY = f"{ROOT}/build/test-key.json"  # Stands in for Microsoft's in online mode.


class Server:
    """A server on its own port. The folder, and with it the world, outlives restarts."""

    def __init__(self, port, **settings):
        self.port, self.lines = port, []
        self.env = dict(os.environ, NO_PROXY="*")
        if settings.setdefault("online_mode", "off") == "on":
            self.env.update(BOT_KEY=KEY, REDBACK_TEST_KEYS=f"{KEY}.public")
        self.dir = tempfile.mkdtemp(prefix="redback-")
        os.symlink(f"{ROOT}/data", f"{self.dir}/data")
        with open(f"{self.dir}/redback.conf", "w") as f:
            f.write(f"port = {port}\n")
            f.writelines(f"{key.replace('_', '-')} = {value}\n" for key, value in settings.items())
        self.world = f"{self.dir}/world/world.rbk"
        self.start()

    def log(self):
        return open(f"{self.dir}/log", errors="replace").read()

    def start(self, *commands):
        """Starts the server and gives it commands for its console."""
        with open(f"{self.dir}/log", "w") as log:
            self.process = subprocess.Popen([f"{ROOT}/redback"], cwd=self.dir, env=self.env, stdin=subprocess.PIPE, stdout=log, stderr=log)
        self.process.stdin.write("".join(c + "\n" for c in commands).encode())
        self.process.stdin.close()
        for _ in range(200):
            if "ready in" in self.log() or self.process.poll() is not None:
                break
            time.sleep(0.05)
        atexit.register(self.process.kill)  # For tests that end early.
        self.check("the server starts", self.process.poll() is None)

    def stop(self, sig=signal.SIGTERM):
        self.process.send_signal(sig)
        code = self.process.wait(20)
        self.check("the server stops", code == (0 if sig == signal.SIGTERM else -sig), code)

    def check(self, what, ok, note=""):
        if not ok:
            self.lines.append(f"FAIL  {what} {note}\n{self.log()[-600:]}")

    def bot(self, *arguments):
        command = [f"{ROOT}/build/bot", arguments[0], f"127.0.0.1:{self.port}", *map(str, arguments[1:])]
        r = subprocess.run(command, env=self.env, capture_output=True, text=True, errors="replace", timeout=170)
        self.lines += [line for line in r.stdout.splitlines() if line]
        self.check(f"bot {arguments[0]}", r.returncode == 0, "\n".join(l for l in r.stderr.splitlines() if "mDNS" not in l)[:900])
        self.check("the server still runs", self.process.poll() is None)
        return r.stdout

    def end(self):
        self.stop()
        shutil.rmtree(self.dir)
        return self.lines


def creative():
    s = Server(19139, generator="flat", spawn_mobs="off", gamemode="creative", operators="Alice")
    s.bot("test")
    s.check("complaints of clients are logged", "The game of Alice could not read packet 77: test?line" in s.log())
    s.stop()
    s.start()
    s.bot("kept")
    s.bot("race")
    return s.end()


def survival():
    s = Server(19141, generator="flat", spawn_mobs="off", operators="Alice", online_mode="on")
    s.bot("survive")
    s.stop()
    s.start()
    s.bot("survived")
    return s.end()


def terrain():
    s = Server(19142, seed=777, gamemode="creative", operators="Alice")
    s.stop()
    s.start("gamerule randomTickSpeed 0", "gamerule mobGriefing false")  # Plants that grow and sheep that graze would be a difference.
    first = s.bot("terrain").splitlines()[-1]
    s.bot("view")
    looted = s.bot("buildings").splitlines()[-1]
    s.stop()
    s.start()
    s.check("the same world after a restart", s.bot("terrain").splitlines()[-1] == first)
    after = s.bot("chest", *looted.split()[1:4]).splitlines()[-1]
    s.check("a looted chest stays so after a restart", after == looted, f"{after} instead of {looted}")
    return s.end()


def life():
    s = Server(19147, seed=777, generator="flat", spawn_mobs="off", operators="Alice")
    s.bot("life")
    s.stop()
    s.start()
    s.bot("lived")
    return s.end()


def machines():
    s = Server(19148, generator="flat", spawn_mobs="off", operators="Alice")
    s.bot("machines")
    s.stop()
    s.start()
    s.bot("machined")
    return s.end()


def work():
    s = Server(19151, generator="flat", spawn_mobs="off", operators="Alice")
    s.bot("work")
    s.stop()
    s.start()
    s.bot("worked")
    return s.end()


def rides():
    s = Server(19152, generator="flat", spawn_mobs="off", operators="Alice, Bob")
    s.bot("ride")
    s.stop()
    s.start()
    s.bot("rode")
    return s.end()


def comforts():
    s = Server(19149, generator="flat", spawn_mobs="off", operators="Alice, Bob")
    s.bot("comforts")
    s.stop()
    s.start()
    s.bot("comforted")
    return s.end()


def nether():
    s = Server(19146, seed=777, generator="flat", spawn_mobs="off", gamemode="creative", operators="Alice")
    s.bot("nether")
    s.stop()
    s.start()
    s.bot("stayed")
    return s.end()


def crashes():
    """Kills servers and damages world files. A server must start with whatever is left."""
    s = Server(19143, generator="flat", spawn_mobs="off", gamemode="creative", operators="Alice")
    s.bot("test")
    s.stop()
    good = open(s.world, "rb").read()
    random.seed(3)
    for n in range(24):
        bad = bytearray(good)
        if n % 3 == 0:
            del bad[random.randrange(40, len(bad)):]
        elif n % 3 == 1:
            bad += random.randbytes(random.randrange(1, 200))
        else:
            bad[random.randrange(30, len(bad))] ^= 1 << random.randrange(8)
        open(s.world, "wb").write(bad)
        s.start()
        s.stop(signal.SIGKILL if n % 2 else signal.SIGTERM)
    open(s.world, "wb").write(good)
    s.start()
    s.bot("kept")
    s.lines = [line for line in s.lines if line.startswith("FAIL")] or ["ok    crashes and damaged world files"]
    return s.end()


def abuse():
    s = Server(19144, generator="flat", spawn_mobs="off", operators="Fuzz0, Fuzz1, Fuzz2, Fuzz3")
    s.bot("fuzz", 4, 3000)
    s.bot("churn", 20, 5)
    return s.end()


def misuse():
    s = Server(19150, generator="flat", spawn_mobs="off", operators="Fuzz0, Fuzz1, Fuzz2, Fuzz3")
    s.bot("mash", 4, 20)
    s.stop()
    s.start()
    s.bot("mash", 2, 3)
    return s.end()


def logins():
    s = Server(19145, generator="flat", spawn_mobs="off", online_mode="on")
    s.bot("login")
    offers(s)
    s.bot("churn", 5, 1)
    return s.end()


def offers(s):
    """Sends connection offers with damaged proofs, none of which may be answered."""
    random.seed(5)
    encode = lambda v: base64.b64encode(v if isinstance(v, bytes) else json.dumps(v).encode()).decode()
    url = lambda v: encode(v).rstrip("=").replace("+", "-").replace("/", "_")
    # The curve point of a valid P-384 key, from the standard's generator.
    point = "04aa87ca22be8b05378eb1c71ef320ad746e1d3b628ba79b9859f741e082542a385502f25dbf55296c3a545e3872760ab73617de4a96262c6f5d9e98bf9292dc29f8f41dbd289a147ce9da3113b5f0b8c00a60b1ce1d7e819d7a431d7c90ea0e5f"
    key = bytes.fromhex("3076301006072a8648ce3d020106052b81040022036200" + point)
    answered = 0
    for n in range(300):
        token = f"{url({'alg': 'ES384'})}.{url({'cpk': encode(key)})}.{url(random.randbytes(96))}"
        inner = json.dumps({"fingerprints": f"{url({'alg': 'ES384'})}..{url(random.randbytes(random.choice((0, 1, 95, 96, 97))))}", "token": token})
        proof = bytearray(encode({"assertion": inner, "idp": {"domain": "x", "protocol": "default"}}).encode())
        for _ in range(n % 4):
            proof[random.randrange(len(proof))] = random.choice(b"AZaz09+/=")
        if n % 7 == 0:
            del proof[random.randrange(len(proof)):]
        lines = ["v=0", "a=setup:actpass", "a=mid:0", "a=fingerprint:sha-256 " + ":".join(["AB"] * 32), "a=identity:" + proof.decode()]
        c = http.client.HTTPConnection("127.0.0.1", s.port, timeout=20)
        c.request("POST", f"/v1/join/{n}", "\r\n".join(lines) + "\r\n")
        answered += c.getresponse().status == 200
        c.close()
    s.check("offers without a valid proof are refused", answered == 0, answered)
    s.lines.append("ok    300 damaged connection offers")


os.chdir(ROOT)
subprocess.run(["build/bot", "keys", KEY], check=True)
failed = False
with concurrent.futures.ThreadPoolExecutor() as pool:
    runs = {pool.submit(f): f.__name__ for f in (creative, survival, life, machines, comforts, work, rides, terrain, nether, crashes, abuse, misuse, logins)}
    for run in concurrent.futures.as_completed(runs):
        try:
            lines = run.result()
        except Exception as e:
            lines = [f"FAIL  {type(e).__name__}: {e}"]
        bad = [line for line in lines if line.startswith("FAIL")]
        failed |= bool(bad)
        print(f"== {runs[run]}: {sum(line.startswith('ok') for line in lines)} passed, {len(bad)} failed")
        print("\n".join(lines if "-v" in sys.argv else bad), end="\n" if bad or "-v" in sys.argv else "")
sys.exit(failed)
