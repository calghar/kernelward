# Pull request

## What changes and why

## Related issue

## How it was tested

## Checklist

- [ ] Every commit has a `Signed-off-by` line (`git commit -s`).
- [ ] `make test`, `make lint` and `go test ./... -race -count=1` pass.
- [ ] `CHANGELOG.md` lists the change under Unreleased.
- [ ] Docs for the changed behaviour are updated.
- [ ] A change to a tool, config key, CLI flag or Helm value is named as a contract change at the top of this description.
- [ ] The change calls no Tetragon write RPC.
- [ ] No secrets, tokens or real cluster event data appear in the diff.
