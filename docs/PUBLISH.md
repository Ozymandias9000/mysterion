# Running your own public library

The public library is a Cloudflare Worker with a D1 database, and it fits the free plan. Run every command from `worker/`.

1. Sign in: `node_modules/.bin/wrangler login`.
2. Create the database with `node_modules/.bin/wrangler d1 create mysterion` and put the printed `database_id` into `wrangler.jsonc`.
3. Apply the schema: `node_modules/.bin/wrangler d1 migrations apply mysterion --remote`.
4. Load the seed entries from `prompts/`, once:
   `node scripts/load.mjs && node_modules/.bin/wrangler d1 execute mysterion --remote --file load.sql`
5. Create a Turnstile widget (Managed) for your hostname in the Cloudflare dashboard and keep its site key and secret.
6. Set the secrets, each typed at the prompt:
   - `TURNSTILE_SECRET`: the Turnstile secret.
   - `VOTER_SALT`: any long random string.
   - `OWNER_TOKEN`: a long random string. Set the same value as `MYSTERION_OWNER_TOKEN` wherever you run `mys pending`.
   - Optional `GITHUB_TOKEN`: a read-only token that raises GitHub's limit for imports.

   For example: `node_modules/.bin/wrangler secret put TURNSTILE_SECRET`.
7. Build and deploy: `MYSTERION_TURNSTILE_SITE_KEY=<site key> node scripts/build.mjs && node_modules/.bin/wrangler deploy`.
8. Point the CLI at it with `MYSTERION_API=https://<your worker URL>`.
9. Check it: open the URL and vote once (the count goes up), then vote again (it doesn't).

The `/admin` page stays closed until you put Cloudflare Access in front of it and set `ACCESS_TEAM`, `ACCESS_AUD` and `ADMIN_EMAILS`. Free-plan capacity is in [DESIGN.md](DESIGN.md).
