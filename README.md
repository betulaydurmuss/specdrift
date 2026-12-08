<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/wordmark-dark.svg">
    <img src="docs/assets/wordmark-light.svg" alt="specdrift" width="460">
  </picture>
</p>

<p align="center">
  <a href="https://github.com/betulaydurmuss/specdrift/actions/workflows/ci.yml"><img src="https://github.com/betulaydurmuss/specdrift/actions/workflows/ci.yml/badge.svg" alt="ci"></a>
  <a href="https://github.com/betulaydurmuss/specdrift/actions/workflows/codeql.yml"><img src="https://github.com/betulaydurmuss/specdrift/actions/workflows/codeql.yml/badge.svg" alt="codeql"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/go-1.25-00add8" alt="go 1.25"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT"></a>
</p>

specdrift compares two versions of an OpenAPI 3 description and tells you
which changes break existing clients. It knows that the same edit means
different things in a request and in a response, so a new required property
is breaking where a client sends it and harmless where a client reads it.
It also checks a description for mistakes, serves it as a mock that
validates requests and invents fitting responses, and prints the history of
an API as a newspaper.

One binary, no dependencies; YAML and JSON are both read by specdrift itself.

![Front page](docs/screenshots/front-page.png)

## Quick start

```sh
go install github.com/betulaydurmuss/specdrift/cmd/specdrift@latest

specdrift diff old.yaml new.yaml           # what changed; exit 1 if anything breaks
specdrift check openapi.yaml               # broken references, undescribed path parameters...
specdrift mock openapi.yaml                # a fake of the API on http://127.0.0.1:8748/
specdrift serve v1.yaml v2.yaml v3.yaml    # the paper on http://127.0.0.1:8747/
specdrift serve -demo                      # three versions of an invented API
```

## In a pipeline

```
$ specdrift diff -min breaking api-1.1.yaml api-2.0.yaml
Pantry API 1.1 -> 2.0: 17 breaking, 5 warnings, 8 other changes across 11 operations

GET /items
  BREAKING  query parameter limit     maximum tightened from 200 to 100
  BREAKING  response 200: [].unit     property "unit" removed from the response
  BREAKING  response 200: [].barcode  may now be null

POST /items
  BREAKING  header parameter X-Household  new required header parameter "X-Household"
  BREAKING  request body: category        property "category" is now required
...
$ echo $?
1
```

`-fail-on` chooses what fails the build (`breaking`, `warning` or `never`),
`-format markdown` writes a summary for a pull request and `-format json`
feeds other tools. [examples/github-actions.yml](examples/github-actions.yml)
compares a pull request's description with the base branch and puts the
result in the job summary.

## What counts as breaking

| Change | Sent in a request | Read in a response |
|---|---|---|
| New required property | breaking | fine |
| Property removed | warning | breaking |
| Property made optional | fine | breaking |
| Enum value added | fine | warning |
| Enum value removed | breaking | fine |
| Value may now be null | fine | breaking |
| Limit tightened (maximum, length, pattern) | breaking | fine |

Plus removed endpoints, new required parameters, removed success responses
and response headers, changed `operationId`s and the rest; the full table is
in [docs/rules.md](docs/rules.md). Operations are matched by method and path
with parameter names ignored, `allOf` is merged before comparing, and
recursive schemas are handled.

## The mock

```
$ specdrift mock api-2.0.yaml
mock of Pantry API 2.0 on http://127.0.0.1:8748/ (10 operations)
11:52:45 POST   /items                                   400 validation: header X-Household: required parameter is missing; body.category: required property is missing
11:52:47 GET    /items?limit=20                          200 generated
```

- Requests are checked against the description: path, query and header
  parameters, the content type and the body. A mismatch gets a 400 that
  lists every problem.
- Responses come from the description's examples, or are invented from the
  schema: UUIDs, dates, emails and patterns that validate, the same answer
  for the same request.
- `Prefer: code=404` asks for another documented response, and
  `Prefer: example=name` for a named example.
- The base path of each server URL works too, so `/v2/items` and
  `/items` both reach the same operation. The file is reloaded when it
  changes.

## The paper

`specdrift serve` takes the versions in order and prints them as editions of
a newspaper that resets itself when a file changes.

| Section | |
|---|---|
| Front page | The headline change, a lead, one story per operation placed by its most serious change, the numbers, and the drift chart: every edition as a halftone column of unchanged, changed, new and withdrawn operations |
| Back issues | Every edition, and any two compared side by side |
| Directory | The operations of an edition as classified ads, stamped new, changed or deprecated |
| Operation | Parameters, request and responses as schema specimens with sample bodies, the operation's history across editions, and a form to try it against the mock |
| The wire | Every request the mock answers, live, with the reason for each refusal |
| Corrections | What `specdrift check` found |

| | |
|---|---|
| ![Operation](docs/screenshots/operation.png) | ![The wire](docs/screenshots/wire.png) |
| ![Directory](docs/screenshots/directory.png) | ![Back issues](docs/screenshots/back-issues.png) |

![Corrections](docs/screenshots/corrections.png)

## Command line

```
specdrift diff [-format text|markdown|json] [-min breaking|warning|info] [-fail-on breaking|warning|never] old new
specdrift check [-format ...] [-min error|warning|info] [-strict] file
specdrift mock [-addr 127.0.0.1:8748] [-validate=true] [-delay 0] file
specdrift serve [flags] file...
  -addr 127.0.0.1:8747          panel
  -mock-addr 127.0.0.1:8748     the mock on its own address as well as under /mock/ ("" to turn off)
  -token / $SPECDRIFT_TOKEN     require a token for the panel API and /mock/
  -listen-any                   allow non-loopback addresses (the panel then needs a token)
  -demo                         three versions of an invented API, with invented traffic
```

## Limits

specdrift reads OpenAPI 3.0 and 3.1. Swagger 2.0 has to be converted first.
`$ref` is followed within the same document only. The YAML reader covers
what descriptions are written in and refuses anchors, aliases and tags with
an error rather than guessing. How it all fits together is in
[docs/architecture.md](docs/architecture.md).

## Running it in a container

```sh
docker compose -f deploy/docker-compose.yml up --build
```

The image runs the demo with the panel and the mock published on the host's
loopback only.

## Security

See [SECURITY.md](SECURITY.md). In short: specdrift only reads the files it
is given, never fetches remote references, bounds file size and nesting, and
keeps the panel and the mock on loopback unless told otherwise.

## License

[MIT](LICENSE)
