# JSON output contract

`explain`, `diff`, and `verify` write one JSON document followed by a newline on successful `--json` invocations. Diagnostics stay on stderr. Ordinary errors leave stdout empty. Incomplete schema validation is the documented exception.

## Typed values

A typed value has `kind`, `sensitive`, and `value`. Kinds are `map`, `array`, `string`, `bool`, `int`, `float`, and `null`. Map values are objects whose members are typed values. Array elements are typed values in their original order. Scalar values use their corresponding JSON representation. Use `kind` to distinguish an integer from an integral float. Integer values are written as exact int64 decimals, so consumers that parse every number as binary64 can lose precision.

A sensitive value retains its kind, sets `sensitive` to true, and emits the string `"<redacted>"` instead of its payload. Original secrets, reference names, and hashes are absent.

## Explain

The top-level object contains `path`, the three typed-value fields, `winner`, and `history`. Each history item has the typed-value fields and `source`. History is earliest first with the winner as the last entry. All revisions of a sensitive path are redacted.

A source has `kind` (`file` or `host`) and `path`. A file source also has `file`, and may include one-based `line` and `column` when known. Host sources have `host_variable`. Paths use RFC 6901 JSON Pointer escaping. Explain accepts terminal values, including empty maps, with no traversal into arrays.

```json
{"path":"/x","kind":"int","sensitive":false,"value":4,"winner":{"kind":"file","path":"/x","file":"/work/production.toml"},"history":[{"kind":"int","sensitive":false,"value":4,"source":{"kind":"file","path":"/x","file":"/work/production.toml"}}]}
```

## Diff

The top-level array is sorted by terminal pointer. Each entry has `path` and `change` (`added`, `removed`, or `changed`). `old` and `new` are typed values when that side exists. An omitted side represents absence. Explicit null uses a typed `null` value. When either side is sensitive, both present sides are redacted. An empty diff is `[]`.

```json
[{"path":"/service/workers","change":"changed","old":{"kind":"int","sensitive":false,"value":2},"new":{"kind":"int","sensitive":false,"value":4}}]
```

## Verify

| stdout object | Exit | Meaning |
| --- | --- | --- |
| `{"status":"ok","schema":"not_configured"}` | 0 | Configuration resolution and reference syntax passed. |
| `{"status":"ok","schema":"validated"}` | 0 | Schema validation passed. |
| `{"status":"incomplete","schema":"incomplete"}` | 2 | A schema compiled and a winning secret reference remains unresolved. stderr also carries a diagnostic. |

`run` emits the child's streams and has no `--json` mode.
