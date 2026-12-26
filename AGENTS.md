# AGENTS.md

- **Stack:** Go 1.27.5+ (`go mod`), PostgreSQL, Docker, Gitlab Actions, GHCR.
- **Architecture:** Hexagonal.

## Mandatory Workflow
- **Explore:** Delegate multi-file searches to `@explorer`.
- **Standards:**
  - Load `architecture` when designing/adding features, modeling domain logic, or handling events;
  - Load `go-conventions` before editing `.go` files.
  - Load `github-actions` before planning and making changes related to the Github Workflows.
  - Load `github-registry` before planning and making changes related to the image registry.
  - Load `docker-images` before editing `Dockerfile` files.
  - Load `postgresql` before editing or optimazing PostreSQL queries.
  - Load `postgresql` before doing any schema or migrations changes.
- **Test & Review:** Always delegate to `@tester` and final multi-file reviews to `@reviewer`.