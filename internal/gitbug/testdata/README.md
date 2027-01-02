# Stored boards

`board-git-bug-0.12.0.bundle` is a board written by tasker 0.13.3, the last release
with git-bug v0.12.0 as a module. `fixture_test.go` checks that it still reads,
changes and merges the same.

**Never make it again with a later tasker.** It stands for the boards that exist: a
test that fails on it means those boards read differently too.

It was made once, on 2027-01-02, with `make-board.sh`, in which two people change
one task at the same time and sync:

```sh
GOBIN="$PWD/bin" go install github.com/greendwin/tasker/cmd/tasker@v0.13.3
sh make-board.sh "$PWD/bin/tasker" "$(mktemp -d)" "$PWD/board.bundle"
```

Ids and times differ on each run, so a new board would need new expectations.
