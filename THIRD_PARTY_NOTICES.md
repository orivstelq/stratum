# Third-party notices

The release binary includes the Go runtime and standard library and uses the following modules. License texts are copied from the pinned sources. The complete module graph and hashes are recorded in `go.mod` and `go.sum`.

| Component | Version | License files |
| --- | --- | --- |
| Go runtime and standard library | Go 1.27.4 | [BSD-3-Clause](licenses/go-LICENSE), [PATENTS](licenses/go-PATENTS) |
| `github.com/pelletier/go-toml/v2` | v2.4.3 | [MIT](licenses/go-toml-LICENSE) |
| `github.com/santhosh-tekuri/jsonschema/v6` | v6.0.3 | [Apache-2.0](licenses/jsonschema-LICENSE) |
| `go.yaml.in/yaml/v3` | v3.0.6 | [MIT and Apache-2.0](licenses/go-yaml-LICENSE), [NOTICE](licenses/go-yaml-NOTICE) |
| `golang.org/x/sys` | v0.50.0 | [BSD-3-Clause](licenses/x-sys-LICENSE), [PATENTS](licenses/x-sys-PATENTS) |
| `golang.org/x/text` | v0.41.0 | [BSD-3-Clause](licenses/x-text-LICENSE), [PATENTS](licenses/x-text-PATENTS) |

`x/sys` is used by the Darwin process-group implementation. Upstream test and tooling dependencies are listed in the [M6 dependency review](docs/m6-audit.md).

Stratum's original code is licensed under the [Apache License 2.0](LICENSE). Third-party copyright remains with the respective holders identified in the upstream texts.
