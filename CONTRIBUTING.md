# Contributing

Issues and pull requests are welcome.

- Keep to the standard library; specdrift has no dependencies, including its
  YAML reader, and should stay that way.
- Run `go test ./...` and `golangci-lint run` before opening a pull request.
- A new comparison rule belongs in `internal/diff` with a test that states
  its level in both directions (request and response). The rules are listed
  in `docs/rules.md`; keep that table in step.
- A YAML construct the reader gets wrong is a bug even if it is rare: add the
  smallest document that shows it to `internal/yaml/yaml_test.go`.
- The panel is plain HTML, CSS and JavaScript under `internal/server/ui`.
  The content security policy forbids inline scripts and styles.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/).
