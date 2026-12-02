# Security

## Reporting a vulnerability

Use the repository's private vulnerability reporting mechanism if enabled, or contact a maintainer through an established private channel. Include the affected version, platform, impact, and a minimal reproduction with synthetic data. Keep real secrets and private configuration out of reports.

## Security boundaries

Stratum is designed for trusted manifests, schemas, layer files, and executables. It follows filesystem links and runs children with the user's privileges. Input-size, depth, and node limits bound parsing. Schema evaluation has no independent work budget and should use trusted schemas. Schema references are restricted to the loaded document and the compiler uses embedded standard metaschemas for dialects.

Inspection redacts values at paths tainted by recognized file-layer secret references. Ordinary strings and host mappings do not imply sensitivity. Only `run` resolves winning secret references from the host environment. It passes selected values to the child without persisting them. This provides no memory-erasure guarantee. Child output and privileged inspection can disclose child data. Avoid putting sensitive material in keys, filenames, or ordinary configuration values.

Process groups support signal forwarding and escalation. They do not confine descendants that leave the group. Terminal descriptors pass through without foreground job control. See the [audit and verification record](docs/m6-audit.md).
