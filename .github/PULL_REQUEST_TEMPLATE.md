## Summary

- What changed and why?

## Testing

- [ ] `cd server && go test ./... -count=1`
- [ ] `cd cli && go test ./... -count=1`
- [ ] `cd dashboard && npm ci && node --test *.test.js`
- [ ] `bash scripts/test-check-private-terms.sh`

## Checklist

- [ ] No personal data, real names/orgs/paths, or secrets (pre-commit hook passed without `--no-verify`)
- [ ] Commits follow Conventional Commits and are signed off (`git commit -s`)
- [ ] Documentation updated (`docs/reference/`, `docs/guide/`, `CHANGELOG.md`) if behavior, flags, or routes changed
- [ ] Security tests and access rules were not weakened
