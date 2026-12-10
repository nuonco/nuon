Invite a user (by email) to an org.

This user will receive an email, and when they next log into the application will be added to the org.

`role_type` is a legacy shorthand for `org_admin` or `org_read_only` across the whole org (the default is `org_admin`). It is stored as the matching org-scoped binding. This endpoint does not accept bindings; use `POST /v1/orgs/current/invites/scoped` to grant standard roles at org, app or install scope.
