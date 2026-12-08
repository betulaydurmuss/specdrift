# Comparison rules

Each change is classified by what it does to a client written against the
old version. **Breaking** means such a client can now fail. A **warning**
means it might, or that something was announced. **Info** is everything
else.

The same schema change can land differently depending on whether it is in
a request (the client writes it) or a response (the client reads it).
Read-only properties are ignored in requests and write-only ones in
responses.

## Operations and parameters

| Change | Level |
|---|---|
| Endpoint removed | breaking; warning if it was already deprecated |
| Endpoint added | info |
| Endpoint deprecated | warning |
| `operationId` changed | warning (generated clients rename the method) |
| Path parameter renamed, same position | info |
| Required parameter added | breaking |
| Optional parameter added | info |
| Parameter made required | breaking |
| Parameter made optional | info |
| Parameter removed | warning |
| Request body added and required, or made required | breaking |
| Request body removed | warning |
| Media type removed, from a request or a response | breaking |
| Success response removed | breaking |
| Error response removed | info |
| Success response added | warning (a client may only expect the old one) |
| Error response added | info |
| Response header removed | breaking |
| Server URL removed | warning |

## Schemas

| Change | In a request | In a response |
|---|---|---|
| Type changed | breaking (integer to number: info) | breaking (number to integer: info) |
| Format changed | warning | warning |
| Now nullable | info | breaking |
| No longer nullable | breaking | info |
| Enum value removed | breaking | info |
| Enum value added | info | warning |
| Enum added where there was none | breaking | info |
| Enum dropped, any value allowed | info | warning |
| Property removed | warning (breaking if unknown properties are refused) | breaking |
| Property made required | breaking | info |
| Property made optional | info | breaking |
| Required property added | breaking | info |
| Optional property added | info | info |
| Minimum raised, maximum lowered, length or item limits tightened | breaking | info |
| Limits relaxed | info | info |
| Pattern added or changed | breaking | info |
| Unknown properties now refused | breaking | - |
| Fewer `oneOf`/`anyOf` alternatives | breaking | warning |
| More `oneOf`/`anyOf` alternatives | warning | breaking |
| Deprecated | warning | warning |

`allOf` members are merged before comparing, so moving a property between
a component and an `allOf` wrapper is not a change. Operations are matched
by method and path with parameter names ignored, so `/items/{id}` and
`/items/{itemId}` are the same operation.

## What `check` reports

| Problem | Severity |
|---|---|
| Unresolved `$ref` | error |
| Path parameter in the template but not described, or described but not in the template | error |
| Path parameter not marked required | error |
| Duplicate `operationId` | error |
| Parameter location other than path, query, header or cookie | error |
| Unknown schema type | error |
| Missing `operationId` | warning |
| Operation with no responses, or no success response | warning |
| Response without a description | warning |
| Array without `items` | warning |
| Required property that is not defined | warning |
| Pattern Go cannot compile | warning |
| Component schema that nothing uses | info |
