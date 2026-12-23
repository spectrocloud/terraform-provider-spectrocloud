# schemadiff

Guards the provider schema while resources and data sources move from the
Terraform Plugin SDK v2 to the Plugin Framework (epic PLT-2526).

`schema_snapshot.txt` is a structural snapshot of the schema Terraform sees from
the real, muxed provider. Each line is one attribute, nested block or resource
version:

```
resource spectrocloud_cluster_aws :: cloud_config{} | list min=1 max=1
resource spectrocloud_cluster_aws :: cloud_config.region | String required
data_source spectrocloud_project :: id | String optional,computed
```

It records attribute names and types, `required` / `optional` / `computed` /
`sensitive` / `deprecated` / `write_only`, nested block nesting and limits, and the
schema version of every resource. Descriptions are not included; the generated docs
cover those.

## Use

```bash
make schema-check      # compare the provider with the snapshot (CI runs this)
make schema-snapshot   # regenerate the snapshot after an intended change
```

`TestProviderSchemaMatchesSnapshot` runs the same comparison in `make test`.

## Rules

- **Migrating a resource or data source must not change the snapshot.** If the
  check fails on a migration PR, the Framework version differs from the SDK v2 one
  (type, optional/computed, block shape, schema version). Fix the code.
- A real schema change, such as a new attribute, updates the snapshot in the same
  PR so reviewers see it.
- The Crossplane provider (provider-palette) builds its CRDs from this schema, so a
  snapshot change is also a CRD change there.

## What it cannot see

The protocol schema does not include `ForceNew` / `RequiresReplace`, plan
modifiers, defaults, validators or `CustomizeDiff`. Check those with tests when
migrating.
