# Contributing

1. Make the change and build with `blood build --release -o redback`. `blood check --all-errors` is faster while you write.
2. Add a check for it to `tools/bot` (`survive.go` for the game, `life.go` for creatures and what grows, burns and explodes, `buildings.go` for structures, `nether.go` for the Nether and portals, `machines.go` for redstone and furniture, `main.go` for everything else).
3. Run `tests/run.sh`. It takes a few minutes and must end with "All tests passed." Tests of single parts are in
   `src/**/*_tests.blood`; `blood test` runs those alone.

## Tests with verified logins

`build/bot keys FILE` makes a key pair that stands in for Microsoft's. Start the server with
`REDBACK_TEST_KEYS=FILE.public` and the bot with `BOT_KEY=FILE`, as `tests/play.py` does. The server
warns about it when it starts: whoever has the private key can join under any name. With
`online-mode = off`, the bot needs no key.

## Style

Short functions, names in plain words, one comment above whatever is not obvious. Nothing may block
the game thread: slow work belongs into `workers.blood`. Everything a client sends is untrusted;
read it with `Reader` and check positions, slots and counts before using them.

## Dimensions

Heights in the code are not those that players see: every dimension has its own range of them, so a
height also says which dimension it is in. `realm` explains it and converts; packets and commands use
the heights of the dimension.
