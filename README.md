# Equity Calculator API

## Container images

GitHub Actions publishes the Go service for Linux/amd64 to
`ghcr.io/gorkagg10/equity-calculator-api`. Each push to `main` publishes
`sha-<full commit SHA>` for the tip of the push. Use that tag to deploy a
specific build or return to an earlier one.

Each same-repository pull request publishes its merge build under
`pr-<number>`. Updates reuse that tag and cancel superseded preview builds.
Fork and Dependabot pull requests build with read-only permissions. The
publisher uses the repository's `GITHUB_TOKEN` with package write access.

For builds eligible for publication, the build job saves the tagged image as
a workflow artifact with one-day retention. The publish job loads that image
on a separate runner and pushes it to GHCR. GHCR retains prior image versions
when a tag moves. Account owners control Actions spending in GitHub billing settings.

To build locally, run `docker build -t equity-calculator-api .`. The service
listens on port 8080 and requires a reachable PostgreSQL database. Pass
`DB_PASSWORD` at runtime and set `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_NAME`
and `DB_SSL_MODE` as appropriate. The binary includes the SQL migrations.

The image runs as UID/GID `65532:65532`. To enforce a read-only root
filesystem, drop all Linux capabilities and prevent privilege escalation,
start it with the following options. Supply the database settings in
`db.env` and keep that file outside version control.

```sh
docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
  --env-file db.env -p 127.0.0.1:8080:8080 equity-calculator-api
```
