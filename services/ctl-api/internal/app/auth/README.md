# Auth Service

This is technically a full stack app. We are building it to conform to the way we have built the other HTTP services,
which are all APIs, to maintain our patterns. At a future date, we will refactor our fx deps and the `cmd`s. For now, we
respect convention.

## Prior Art

This service borrows heavily from https://github.com/vouch/vouch-proxy.

## Configs

New env vars for auth.nuon.co

| Env var                   | Description                                                                                 | Scope        |
| ------------------------- | ------------------------------------------------------------------------------------------- | ------------ |
| ROOT_DOMAIN               | The root domain for all the services. e.g. byoc.org.co.                                     | All Services |
| NUON_AUTH_SESSION_KEY     | Session Key for nonce                                                                       | Auth Service |
| NUON_AUTH_ALLOWED_DOMAINS | Domains from which any user can register. Usually the org email.                            | Auth Service |
| NUON_AUTH_ALLOW_ALL_USERS | Whether or not any user with an email from an allowed domain should be allowed to register. | Auth Service |
| DISABLE_ACCOUNT_SIGNUP    | Kill switch. When true, login never creates a new account, including for pending invites and providers with `allow_all_users` set. Existing accounts can still sign in. An `@nuon.co` email bypasses this. | Auth Service |
| NUON_AUTH_SELF_SIGNUP_ORG_ID  | Org that eligible new users are offered on the Join screen. Set together with `NUON_AUTH_SELF_SIGNUP_DOMAINS`; leave both empty to turn self-signup off. | Auth Service, Public API |
| NUON_AUTH_SELF_SIGNUP_DOMAINS | Comma-separated email domains that qualify. When `NUON_AUTH_ALLOWED_DOMAINS` is set, every entry must also be in it, or the service does not start. | Auth Service, Public API |
| NUON_AUTH_SELF_SIGNUP_ROLE    | Role granted on joining: `org_reader` (default) or `org_editor`. | Auth Service, Public API |
| DISABLE_ORG_CREATION      | Kill switch. When true, `POST /v1/orgs` and onboarding org creation are rejected. Attaching an existing org still works. An `@nuon.co` account bypasses this. | ctl-api |

We construct a domain from the root domain by prefixing `auth` to it. e.g. `app`.`byoc.org.co`. This becomes the service
domain which the service understands itself to be available at .

<!-- prettier-ignore-start -->
> [!IMPORTANT]
> These values are required. If they do are not present, the service will not start.

> [!NOTE]
> `NUON_AUTH_ALLOW_ALL_USERS` defaults to false.

> [!NOTE]
> `DISABLE_ACCOUNT_SIGNUP` and `DISABLE_ORG_CREATION` default to false. Set either to `true` to turn that path off. `DISABLE_ACCOUNT_SIGNUP` overrides `NUON_AUTH_ALLOW_ALL_USERS` and a provider's `allow_all_users`. An `@nuon.co` email still gets through both switches.

> [!NOTE]
> An empty `NUON_AUTH_ALLOWED_DOMAINS` lets any email domain sign in.

<!-- prettier-ignore-end -->

## Self-signup

The `NUON_AUTH_SELF_SIGNUP_*` settings form one policy for the whole deployment. When a new user signs in and qualifies,
the service creates their account and a pending offer (`org_signup_offers`). The offer grants nothing. The dashboard shows
it at `/join`, and the user receives the configured role when they accept.

- Only the provider configured through env vars creates offers. A provider added to the database does not.
- The provider must report the email as verified. Google must also return a Workspace domain (`hd`) that is in
  `NUON_AUTH_SELF_SIGNUP_DOMAINS`, so list the Workspace primary domain as well as any alias domain. GitHub never qualifies.
- A qualifying user can create an account when `NUON_AUTH_ALLOW_ALL_USERS` is false. `DISABLE_ACCOUNT_SIGNUP` still
  blocks them.
- Offers are created only with the account. Someone who already has an account needs an invite.
- An invite to the same org replaces the offer. Any change to the user's access in that org also closes it, so a removed
  member cannot rejoin.
- If historical invites differ only in email casing, only the newest invite for that org applies. Accepting or revoking
  it clears older pending duplicates.
- Acceptance uses the Nuon account and checks the current target org, email domain and provider type. It grants the role
  configured at acceptance. Email verification and Google's Workspace domain are checked at signup only. Changing the
  OIDC issuer without changing provider type does not invalidate pending offers.

## Identity Providers

This service depends on a the table `identity_providers` and on the default identity provider configured via env vars.

### Configs

There are two sources for configurations.

1. Env vars: a default provider must be provided via env vars. If these configs are not provided, the service will not
   start up.
2. Database: additionaly `IdentityProvider`s can be created. These store the configs in a json column.

#### Env Var Configs

| Env var                 | Description                                                          |
| ----------------------- | -------------------------------------------------------------------- |
| nuon_auth_provider_type | one of 'oidc', 'google', 'github'                                    |
| nuon_auth_client_id     | Client ID                                                            |
| nuon_auth_client_secret | Client Secret                                                        |
| nuon_auth_issuer_url    | Issuer URL                                                           |
| nuon_auth_redirect_url  | Redirect URL                                                         |
| nuon_auth_provider_name | Optional label shown on the sign-in page. Defaults to a type-derived |
|                         | name ('Single Sign-On', 'Google', 'GitHub').                         |

#### Examples

For these examples, assume the BYOC Nuon is deployed with the following ROOT_DOMAIN: `byoc.org.co`.

**Auth0** as a generic OIDC provider

| Env var                 | Value                        |
| ----------------------- | ---------------------------- |
| nuon_auth_provider_type | 'oidc'                       |
| nuon_auth_client_id     | `[secret]`                   |
| nuon_auth_client_secret | `[secret]`                   |
| nuon_auth_issuer_url    | `https://audience.auth0.com` |
| nuon_auth_redirect_url  | `auth.byoc.org.co/auth`      |

**Google** as an OAuth provider

| Env var                 | Value                   |
| ----------------------- | ----------------------- |
| nuon_auth_provider_type | 'google'                |
| nuon_auth_client_id     | `[secret]`              |
| nuon_auth_client_secret | `[secret]`              |
| nuon_auth_redirect_url  | `auth.byoc.org.co/auth` |

### in-database configs

If additional IdPs must be created, we need to add to the `identity_providers` table. At the time of writing, only
install-wide configs are supported. This means any providers added this way will be available to all users of the
install. As such, these are created via and admin api endpoint.

Future: in the future we'll add support for org-specific IdPs. At that point, an org-specific endpont on the public api
may be added.

### Examples

**Auth0** as a generic OIDC provider

```json
{
  "enabled": true,
  "name": "Acme SSO",
  "allow_all_users": false,
  "provider_type": "oidc",
  "openid_config": {
    "client_id": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
    "client_secret": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",
    "issuer_url": "https://audience.auth0.com",
    "redirect_url": "http://auth.byoc.org.co/auth"
  }
}
```

**Github**

```json
{
  "enabled": true,
  "provider_type": "github",
  "github_config": {
    "client_id": "XXXXXXXXXXXXXXXXXXXX",
    "allowed_orgs": ["999999999"],
    "redirect_url": "https://auth.byoc.org.co/auth",
    "allowed_teams": ["1111111"],
    "client_secret": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
  }
}
```

Default scopes are, `user:email` and `read:user`.

<!-- prettier-ignore-start -->
> [!IMPORTANT]
> If a user does not have a public email, they will not be able to authenticate.

> [!IMPORTANT]
> If a user's primary email does not have an allowed domain, they will not be able to authenticate.

<!-- prettier-ignore-end -->

### Loading Order

The default provider is required for startup. this default provider is composed from the provider configs loaded from
the env files.

After startup, we load the rest of the providers with a helper called `getIdentityProviders`. This helper loads the
default provider from the env and then loads any additional providers from the database, oldest first. That ordering is
the sign-in page's button order, so the env provider is always the first button.

Providers are identified by their ID. The env provider has no database row, so it gets the synthetic ID
`default-<provider_type>` (`app.EnvIdentityProviderID`); database providers use their row ID. `/login?provider=<id>`
still accepts a bare provider type for links minted before providers became individually addressable, which resolves to
the first enabled provider of that type.

### Provider Lookup

| Function                                       | Purpose                                                              |
| ---------------------------------------------- | --------------------------------------------------------------------- |
| `getIdentityProvider(ctx, ref)`                | Main entry point - resolves an ID, falling back to a bare type       |
| `getIdentityProviderByType(ctx, ProviderType)` | Looks up the first `IdentityProvider` of a type (env first, then DB) |
| `getDefaultIdentityProvider()`                 | Builds `IdentityProvider` from env vars only                         |
| `createProviderFromIdentityProvider(ip)`       | Converts `IdentityProvider` model to `Provider` interface            |

### Uniqueness

Any number of providers of a given type can be configured: one through env vars, the rest in the database. Two OIDC
providers (say Auth0 for staff and Entra for contractors) is the case this exists for. Registering the same application
twice - same type, client ID and, for OIDC, issuer - is rejected with a 409.

Because several providers can share a type, `provider_type` no longer identifies a provider. `account_identities` is
keyed on `(identity_provider_id, sub)` and `(account_id, identity_provider_id)` instead, and `identity_provider_id`
carries the env sentinel for accounts that signed in through the env provider. It is deliberately not a foreign key:
the env provider has no row, and `ON DELETE SET NULL` would collapse a deleted provider's identities onto each other.

`nuon_auth_allow_all_users` is deployment-wide, which cannot express "staff IdP open to
self-signup, contractor IdP invite-only". A provider may set `allow_all_users` to override it;
leaving it unset keeps the deployment-wide behaviour.

Creating or updating a DB-configured OIDC provider runs discovery against the issuer and rejects
the request if it fails. Env providers get that check at boot; without this a typo in the issuer
surfaced as a 500 on someone's first login rather than an error for the admin who typed it.

Give each provider a `name` when there is more than one. Without one, the sign-in page falls back to a type-derived
label, and for OIDC it shows the issuer host underneath so two unnamed OIDC buttons are still distinguishable.

## Internals

### Templates

This is the only service that is using templates. Even then, all templates are "namespaced" with auth so they are all
registered with this naming convention `auth/*.tmpl`. The files are all named `*.html.tmpl`.

### Middleware

This service does need or know about the Org or Auth middleware in use by the other API services. This service has only
a few endpoints so it doesn't actually implement an auth middleware for its own use and instead relies on the session.

### Session

The auth service maintains a short lived session, `nuon-auth-session`, to store the next url (final destination) and the
provider type. This session is deleted as soon as the auth flow is complete and is only ever available to the auth
service itself. The service uses the `NUON_AUTH_SESSION_KEY` to sign the cookie for the session (HMAC-SHA256).

### Cookie

When auth is complete, the auth provider sets a cross domain cookie `X-Nuon-Auth` that is accessible to any service on
`ROOT_DOMAIN` (e.g. `byoc.org.co`). This cookie is invalidated when a user visits `/logout`.

## Forthcoming

#### SAML

SAML support will be built into this service.

#### SCIM

SCIM support will be built into this service.

#### Runner Auth

We have a method to identify the runner via a presigned sts get caller identity call.

1. Runner creates a presigned STS GetCallerIdentity request (doesn't send it)
2. Runner sends the presigned request details to your service
3. Your service makes the actual STS call using those headers
4. AWS validates the signature and returns the caller identity
5. Your service validates the identity matches expected runner

### Additional Claims

We'd like to add support for additional claims so the IdP can provide additional details about the user. This is a
future-looking feature leaving room for the concept of roles and org access.

| attr   | desc                                                                    |
| ------ | ----------------------------------------------------------------------- |
| groups | list of strings where each string is a group such as admin or developer |
| orgs   | list of strings where each string is, ideally, an org id or an org slug |

## Caveats & Limitations

### Changing a Provider of a Given Type

Changing an env-var provider to a different provider of the same type is likely to cause issues. At this time, this is
not explicitly supported. This applies to both, env-var based IdPs and in-database IdPs. Adding a second provider
instead of repointing the first one avoids this entirely.

### Preflight

`nctl` preflight validates the env-configured provider, including real OIDC discovery against the issuer. It cannot see
database-configured providers at all.

## CLI Flow

To login via the CLI:

```bash
nuon auth login
```

This will pull down the cli configs from the api. If Nuon Auth is enabled, it will use the auth service for
authentication.

The CLI uses the OAuth 2.0 device authorization grant ([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)). The server
issues both codes:

- `device_code`: a 256-bit secret that only the CLI sees. It is used to poll `/device/token` and is never shown in a
  browser or put in a URL.
- `user_code`: a short `XXXX-XXXX` code (consonants only) that the CLI prints. The user types it in at `/device`.

The CLI opens `verification_uri_complete` (`/device?user_code=XXXX-XXXX`), which only pre-fills the entry form. The
user still submits the code and then approves it on a confirmation page that tells them to check it against their
terminal. If the user is not authenticated, `/device` redirects to login and returns to the same link afterwards.

> [!WARNING] A pre-filled link can be phished: an attacker can start a request, send the victim the link, and collect the
> token if the victim approves. The expiry, the confirmation copy and the requester details reduce this but don't remove
> it. See NUO-1126. The approval page shows the requesting IP, user agent and time so the user can check the
request is theirs before approving or denying it. Both codes expire after 10 minutes, and a request can be decided and
redeemed only once.

```
 Flow

 CLI                                 Browser                              Server
  |-- POST /device/authorize ------------------------------------------------->|
  |<-- {device_code, user_code, verification_uri, expires_in, interval} -------|
  |-- Print user_code, open link ----->|                                      |
  |                                     |-- GET /device?user_code= (cookie) -->|
  |                                     |-- POST /device user_code=XXXX-XXXX ->|
  |                                     |<-- Requester IP / UA / time ---------|
  |                                     |-- POST /device/approve ------------->|
  |                                     |            (binds request → account_id)
  |-- POST /device/token grant_type=...device_code&device_code=... ----------->|
  |<-- 400 {error: "authorization_pending"} (until approved) ------------------|
  |<-- 200 {access_token: "tok..."} -------------------------------------------|
```

CLIs from before this flow generated their own code and called `GET /device/code` and `GET /device/token`. Those
endpoints now return an error telling the user to upgrade.
