-- Built-in OAuth 2.1 for the MCP endpoint. Users approve an assistant with
-- their agentbox sign-in; the assistant gets short-lived opaque access tokens
-- and rotating refresh tokens. Codes, tokens, and client secrets are stored
-- only as SHA-256 hashes.
create table if not exists oauth_clients (
  id text primary key,
  name text not null,
  redirect_uris text[] not null,
  secret_hash text,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null
);
create index if not exists oauth_clients_created_idx on oauth_clients (created_at);

create table if not exists oauth_grants (
  id text primary key,
  user_id text not null references users(id) on delete cascade,
  client_id text not null,
  client_name text not null,
  resource text not null,
  scopes text[] not null,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  last_used_at timestamptz,
  revoked_at timestamptz
);
create index if not exists oauth_grants_user_idx
  on oauth_grants (user_id, created_at desc)
  where revoked_at is null;

create table if not exists oauth_codes (
  code_hash text primary key,
  grant_id text not null references oauth_grants(id) on delete cascade,
  client_id text not null,
  redirect_uri text not null,
  resource text not null,
  scopes text[] not null,
  code_challenge text not null,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  consumed_at timestamptz
);
create index if not exists oauth_codes_grant_idx on oauth_codes (grant_id);

create table if not exists oauth_tokens (
  token_hash text primary key,
  grant_id text not null references oauth_grants(id) on delete cascade,
  kind text not null,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  -- A refresh token's first use. A spent token stays as a tombstone until it
  -- expires so that a replay after the reuse grace revokes the grant.
  spent_at timestamptz,
  constraint oauth_tokens_kind_check check (kind in ('access', 'refresh'))
);
create index if not exists oauth_tokens_grant_idx on oauth_tokens (grant_id);

-- ChatGPT and Claude connectors used to carry an API key in the MCP URL query.
-- The MCP endpoint no longer reads ?key=, so these keys can no longer serve
-- their purpose. Revoke them; users reconnect with OAuth.
update api_keys
set revoked_at = now(),
    updated_at = now()
where purpose in ('chatgpt', 'claude')
  and revoked_at is null;
