Create an API token for a service account in the current org.

Only service-account tokens are supported: `account_id` must be a service
account in the current org (see `POST /v1/service-accounts`). The token
uses the service account's current bindings.

Issuance requires org-wide `token.create` for both customer-managed and
resource-managed service accounts. Org Admin includes this capability;
install- or app-scoped administration alone is insufficient.

Managed credentials provide direct workload authority, including runner/job
protocols and state access, rather than only configured workflow execution.
Issuance reuses the existing identity and grants; it does not restore deleted
accounts or revoked bindings, or claim a runner job. The service account must
belong to the selected org and retain valid bindings there.

The token secret is returned only in this response; it cannot be
retrieved again. Defaults to a duration of one year (`8760h`) if
`duration` is not specified. If `invalidate` is set, all existing tokens
for the service account are revoked before the new token is created; for
a workload account this also disconnects processes using its current
tokens.
