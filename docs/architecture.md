# Architecture

```
cmd/specdrift        diff, check, mock, serve
internal/yaml        a YAML and JSON reader that keeps key order
internal/spec        the OpenAPI 3 model: operations, parameters, schemas, problems
internal/diff        comparison and classification
internal/report      text, Markdown and JSON output
internal/news        a front page written from a comparison
internal/mock        routing, request validation, response invention, traffic log
internal/demo        three editions of an invented API and invented traffic
internal/server      JSON API, /mock/, server-sent events, the embedded panel
```

## Reading a description

There is no YAML package in the standard library, so `internal/yaml`
reads the subset that API descriptions are written in: block and flow
collections, all scalar styles and block scalars. It produces an ordered
tree, which matters for a panel that should list paths in the order the
author wrote them. Anchors, aliases and tags are refused rather than half
supported; they are rare in descriptions and are how a small file becomes a
large one.

`internal/spec` builds the model in two passes. Component schemas are
created empty first, so a `$ref` anywhere, including a schema's reference to
itself, resolves to the same pointer. Other references (parameters,
responses, request bodies, headers, examples) are followed in the tree.
Problems that do not stop the model being built are collected instead of
failing the load, which is what `check` prints.

## Comparing

`internal/diff` matches operations by method and path template, then walks
parameters, bodies and responses. Schemas are compared through `Flatten`,
which merges `allOf`, with a set of visited pairs so that recursive types
end. Every comparison carries a direction, request or response, and the
rules in [rules.md](rules.md) pick the level from the change and the
direction.

## The mock

Routes are compiled from path templates and tried with the most literal
characters first, so `/items/bulk` wins over `/items/{id}`. The path of each
server URL is accepted as a prefix as well. Parameters are coerced
from strings to the type their schema asks for and validated with the same
validator as bodies. Responses use, in order: a named example asked for
with `Prefer: example=`, the media example, the first named example, and
finally a value invented from the schema, seeded from the request so the
same request gets the same answer. Every request lands in a ring of 500
log entries that the panel's wire page streams.

## The panel

`serve` loads every file once, then checks their modification times every
two seconds. A file that no longer parses keeps its last good version and
shows its error on the back issues page. When the newest file changes the
mock switches to it and open pages show a late-edition banner.

The front page is written by `internal/news` from a comparison: the
headline names the biggest story, the deck the first three distinct
changes, and each operation becomes a story placed by its most serious
change. The drift chart shows every edition as a column split into
unchanged, changed and new operations, with withdrawn ones below the line.
