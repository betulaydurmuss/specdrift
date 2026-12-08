# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub's
[security advisories](https://github.com/betulaydurmuss/specdrift/security/advisories/new)
rather than a public issue.

## What specdrift reads

- Only the files named on the command line. `$ref` is followed inside the
  same document only; specdrift never fetches a remote or relative file.
- Files over 32 MB are refused, and the YAML reader refuses anchors,
  aliases and tags, so a small document cannot expand into a huge one.
- Schemas that refer to themselves are walked with a visited set and a
  depth limit when comparing, printing, validating and inventing values.

## The mock

- It answers with examples from the description or invented values. It
  never forwards a request anywhere and keeps nothing but a log of the last
  500 requests in memory.
- Request bodies are read up to 1 MB.
- It sends `Access-Control-Allow-Origin: *` so a front end on another port
  can call it. That is deliberate for a mock; do not put real data in the
  examples of a description you serve to a network.

## The panel

- It listens on `127.0.0.1:8747` and the mock on `127.0.0.1:8748`. An
  address outside loopback needs `-listen-any`, and the panel then also needs
  a token (`-token` or `$SPECDRIFT_TOKEN`), because it shows the whole
  description.
- With a token set, every API request and every request under `/mock/` must
  carry it as a bearer header or a `token` query parameter, compared in
  constant time. `/healthz` is the only open route.
- The panel is read-only: nothing in it changes a file.
- Pages are served under a strict content security policy: scripts and
  styles come from the binary itself, nothing inline, no third-party hosts.
