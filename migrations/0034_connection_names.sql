-- People can rename a key or an app they connected. Both columns stay null until
-- then. A key keeps the name it was made under, so it can be given back.
alter table api_keys add column original_name text;
-- What the person calls a connected app. client_name stays what the app is.
alter table oauth_grants add column label text;
