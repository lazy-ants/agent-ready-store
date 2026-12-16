# Contributing

Thanks for helping. This is a small tool and the aim is to keep it small, honest and well tested.

## Setup

```
git clone https://github.com/lazy-ants/agent-ready-store
cd agent-ready-store
make check
```

You need Go 1.22 or newer. There are no dependencies outside the standard library, and new ones need a strong reason.

## Adding or changing a check

1. A check is a pure function `func(*check.Evidence) check.Result` in `internal/check`. It must not touch the network: the audit gathers the evidence, the check judges it.
2. Register it in `internal/check/registry.go`. The scored weights must add up to 100 (a test enforces it), so moving points between checks is a deliberate change. Say why in the pull request.
3. Cover the happy path, the missing-file case, the unreadable case (network error and 5xx) and any boundary. Absent evidence must never earn points by accident.
4. If the change moves the score of a fixture store, update the expectations in `internal/cli/e2e_test.go` in the same commit and explain the new numbers.
5. Be honest about uncertainty. If a signal is a heuristic, say so in the result notes and in the README's limits section. Do not assert endpoints or behaviour you cannot verify.

## Tests

- Use `httptest` and the fixtures in `internal/testsite`. Tests must not contact real websites.
- Do not add scores of real, third-party stores to the repository, in tests, docs or issues.
- Keep tests deterministic. Avoid sleeps longer than a few hundred milliseconds.
- `go test -race ./...` must pass.

## Style

- `gofmt` clean, `go vet` clean.
- Small commits with a conventional prefix: `feat`, `fix`, `test`, `docs`, `ci`, `chore`.
- Public behaviour (flags, exit codes, JSON fields) is documented in the README. Change both together.

## Reporting problems

Open an issue with the command you ran, the output, and what you expected. For a security problem, see [SECURITY.md](SECURITY.md) instead.
