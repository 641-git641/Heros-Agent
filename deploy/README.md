# deploy

Local-development only. These files are mounted by `compose.yaml`; they are not
production configuration.

- `postgres/init/01-databases.sql`: creates the `temporal` and
  `temporal_visibility` databases used by `temporalio/auto-setup`.
- `seaweedfs/s3.dev.json`: SeaweedFS S3 credentials for local development.
  These are deliberately simple defaults, not secrets. Replace both this file
  and the `s3init` environment together for any shared environment.

Production must use managed Postgres/Temporal/S3 (or a reviewed on-prem
deployment), pin image digests, and inject credentials from a secret manager.
