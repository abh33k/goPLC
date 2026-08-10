# Repository Rules

- Existing tests are the validation baseline. Run them before creating new test code.
- Prefer extending the nearest existing test over adding a new package or helper.
- Every new IPC operation, workflow transition, mailbox tag, UI action, and fault path requires a corresponding test.
- Use `tests/mock/FakeLoftware` for Loftware REST and label downloads.
- Keep unit tests colocated with implementation packages; use `e2e_test/` for module integration tests and `tests/e2e/` for public full-system tests.
- Tests must be deterministic, isolated with `t.TempDir()`, and safe under `-race` where applicable.
- Run `./tests/run_tests.sh all`, explicit workspace `go vet`, and explicit workspace `go build` before considering a change validated. The root module contains a `samples` package whose default multi-package build output conflicts with the existing `samples/` directory.
- Do not modify production scripts or test infrastructure merely to hide a failing test.
