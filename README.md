# One-Prompt

Write a post once and publish it to your social accounts. One-Prompt connects LinkedIn, X (Twitter), Threads, Instagram and Reddit, drafts a version of your post for each network within its character limit, publishes now or at a scheduled time, and keeps a history of everything you have shared.

This repository holds the whole app:

| Folder | What it is | Stack |
|---|---|---|
| [`client/`](client) | Web app: compose, draft with AI, schedule and review posts | React, TypeScript, Vite, Tailwind CSS, shadcn/ui, TanStack Query |
| [`server/`](server) | REST API: auth, OAuth connections, AI drafting, publishing, scheduled posts | Go 1.26, `net/http`, PostgreSQL with `pgx`, `golang-jwt`, `x/oauth2` |

## How it fits together

- **Accounts:** the client signs users in through the server, which issues JWTs (in a `jwt` cookie and in the response body) and verifies email with a one-time code.
- **Connections:** each platform is connected with OAuth. The server stores the tokens and refreshes them: X and Reddit tokens before they expire, Threads and Instagram long-lived tokens when they are within a week of expiry (also from a background job). LinkedIn issues 60-day tokens without refresh, so the user reconnects when one expires.
- **AI drafting:** the server asks the AI provider for one draft per network and enforces each limit (LinkedIn 3000, X 280, Threads 500, Instagram 2200, Reddit title 300 and body 40000). OpenRouter is used when `OPENROUTER_API_KEY` is set, OpenAI otherwise. No AI key is shipped to the browser.
- **Publishing:** posts go out immediately, or are queued and published by the scheduler at the chosen time. Results are recorded so the client can show the history.

## Run it locally

You need Go 1.26 or newer, Node.js 18 or newer (for the client) and PostgreSQL.

**Server**

```sh
cd server
cp .env.example .env    # then fill in DATABASE_URL, MY_SERCET_KEY and the keys you have
make migrate            # or: go run ./cmd/api migrate
make run                # or: go run ./cmd/api   (listens on PORT, default 3000)
```

`make run` also applies pending migrations at startup unless `AUTO_MIGRATE=false`. Check it with `curl localhost:3000/health`.

**Client**

```sh
cd client
cp .env.example .env    # VITE_API_BASE_URL=http://localhost:3000
npm install
npm run dev             # http://localhost:8080
```

Without SMTP credentials you can still sign up locally: set `DEV_LOG_EMAIL_CODES=true` and the verification code and password-reset links are written to the server log instead of being emailed. The server refuses that flag when `NODE_ENV=production`.

## Server configuration

All settings are environment variables (or `server/.env`); [`server/.env.example`](server/.env.example) lists every one. The names are the ones the old Node server used, so an existing `.env` keeps working.

| Variable | Purpose |
|---|---|
| `DATABASE_URL` | Postgres URL. Prisma-style `?schema=` is understood. On Neon, use the pooled host (`ep-…-pooler…`). |
| `DIRECT_URL` | Direct (unpooled) URL used only for migrations, which hold a session advisory lock that a transaction pooler cannot keep. |
| `DB_MAX_CONNS`, `DB_QUERY_EXEC_MODE` | Pool size per instance (default 5). Exec mode `auto` switches pgx to `cache_describe` behind a transaction pooler, so no named prepared statements are needed. |
| `MY_SERCET_KEY` | JWT signing secret (`JWT_SECRET` is also accepted). |
| `PORT`, `NODE_ENV` | Listen port; `production` makes the session cookie `SameSite=None; Secure`. |
| `CLIENT_URL` | Frontend origin, used in password-reset links. |
| `CORS_ORIGINS` | Comma-separated allowed origins. Empty reflects any origin, as before; set it in production. |
| `PUBLIC_BASE_URL`, `UPLOADS_DIR` | Threads and Instagram fetch images by URL, so uploads are served from `PUBLIC_BASE_URL/uploads`. |
| `CLIENT_ID`, `CLIENT_SECRET`, `LINKEDIN_REDIRECT_URI` | LinkedIn app. |
| `X_CLIENT_ID`, `X_CLIENT_SECRET`, `X_REDIRECT_URI` | X app (OAuth 2.0 with PKCE). |
| `THREADS_APP_ID`, `THREADS_APP_SECRET`, `THREADS_REDIRECT_URI` | Threads app. |
| `INSTAGRAM_APP_ID`, `INSTAGRAM_APP_SECRET`, `INSTAGRAM_REDIRECT_URI` | Instagram app (Instagram API with Instagram Login). |
| `REDDIT_CLIENT_ID`, `REDDIT_CLIENT_SECRET`, `REDDIT_REDIRECT_URI`, `REDDIT_USER_AGENT` | Reddit app. |
| `SMPT_USER`, `SMPT_PASSWORD`, `SENDER_EMAIL`, `SMTP_HOST`, `SMTP_PORT` | Email through the Brevo SMTP relay. |
| `OPENROUTER_API_KEY`, `OPENROUTER_MODEL`, `OPENAI_API_KEY`, `OPENAI_MODEL` | AI drafting. |
| `SCHEDULER_*`, `MAINTENANCE_INTERVAL` | Scheduler tick, batch size, retry attempts; token maintenance interval. |
| `AUTH_RATE_LIMIT_PER_MINUTE`, `AI_RATE_LIMIT_PER_MINUTE` | In-memory rate limits per instance. |

Every OAuth redirect URI points at the frontend's `/dashboard`; the client sends the code and `state` back to `/access/<platform>/token`.

## Database and migrations

The schema lives in plain SQL in [`server/migrations`](server/migrations) and is embedded in the binary. The first files are the original Prisma migrations, unchanged, so the tables and columns are exactly the ones Prisma created. On a database that Prisma already manages, the migrator reads `_prisma_migrations`, records those migrations as applied without re-running them, and only adds what is new (the `ScheduledPost` tables). Applied versions are tracked in `schema_migrations`, and a Postgres advisory lock stops two instances from migrating at once.

```sh
go run ./cmd/api migrate
```

**Neon.** The production database is the Neon project "One-Prompt" (branch `production`). `DATABASE_URL` is the pooled connection (PgBouncer, transaction mode) and `DIRECT_URL` the direct one. The migrator and `AUTO_MIGRATE` use `DIRECT_URL` when it is set. The server detects the pooled host and uses pgx's `cache_describe` mode: each query is sent as an unnamed Parse/Bind/Execute in one round trip, so nothing depends on a prepared statement surviving on one server session. `sslmode=require` and `channel_binding=require` from the Neon string are passed to pgx unchanged (pgx then requires SCRAM-SHA-256-PLUS). The pool stays small (`DB_MAX_CONNS=5`) and idle connections close after 5 minutes so the compute can scale to zero.

## Tests

```sh
cd server
make test-unit          # no database needed; database tests are skipped
make test               # all tests, with the race detector
go vet ./...
```

`make test` sets `TEST_DATABASE_URL` (default `postgresql://localhost:5432/postgres`); each database test creates and drops its own database there. Platform and AI APIs are replaced by a local mock in the tests: OAuth exchange and refresh for every platform, the Threads and Instagram container-then-publish flow, X media upload, Reddit submit errors, the scheduler's exactly-once claim across several instances, retries and quotas.

## Docker

```sh
cd server
make docker             # docker build -t oneprompt-api .
docker run --env-file .env -p 3000:3000 oneprompt-api
```

The image is a static binary on distroless (about 13 MB), runs as a non-root user and has a `HEALTHCHECK` (`/app/api healthcheck`). Run `docker run ... oneprompt-api migrate` to migrate without serving.

## API overview

| Area | Endpoints |
|---|---|
| Auth | `POST /auth/signup`, `/auth/login`, `/auth/logout`, `/auth/otp`, `/auth/verifyOTP`, `/auth/resetPassword`; `GET /auth/me` (profile and plan quota) |
| Connections | `GET /access/<platform>/login` (redirect), `GET /access/<platform>/token`, `GET /access/<platform>/status`, `DELETE /access/<platform>/disconnect`, `GET /access/general/connections` |
| Publish now | `POST /access/linkedin/textShare`, `/access/linkedin/imgVideoShare`, `/access/twitter/shareTweet`, `/access/twitter/shareImgWithTweet`, `/access/threads/share`, `/access/instagram/share`, `/access/reddit/share` |
| Scheduling | `POST /access/general/schedule`; `GET /access/general/scheduled`; `GET`, `PATCH`, `DELETE /access/general/scheduled/{id}` |
| History and plan | `GET /access/general/allPosts`, `POST /access/general/updatePostCount` |
| AI | `POST /ai/draft` `{prompt, platform}` |
| Ops | `GET /health` |

`<platform>` is one of `linkedin`, `twitter`, `threads`, `instagram`, `reddit`. Errors use `{ "success": false, "message": "..." }`, as before.

**Scheduling, exactly once.** The scheduler claims due posts with `SELECT … FOR UPDATE SKIP LOCKED` and marks them `publishing` in the same committed statement, so several instances never publish the same post. A failed attempt is recorded (`lastError`) and retried with backoff when the error is temporary (network, 429, 5xx), up to `SCHEDULER_MAX_ATTEMPTS`. A post left in `publishing` by a crashed instance is marked failed, not retried, because it may already be live. Editing a failed post puts it back in the queue.

## Platform setup notes

- **LinkedIn:** a LinkedIn app with the "Sign In with LinkedIn using OpenID Connect" and "Share on LinkedIn" products (`openid profile email w_member_social`).
- **X:** a project app with OAuth 2.0 enabled as a confidential client, scopes `tweet.read tweet.write users.read media.write offline.access`, and an API plan that allows posting and media upload.
- **Threads:** a Meta app with the Threads use case (`threads_basic`, `threads_content_publish`); App Review for accounts beyond the app's testers.
- **Instagram:** a Meta app with "Instagram API with Instagram Login" (`instagram_business_basic`, `instagram_business_content_publish`). Only Business or Creator accounts can publish, every post needs at least one JPEG, and App Review is needed beyond testers. `PUBLIC_BASE_URL` must be reachable from the internet so Meta can fetch the images.
- **Reddit:** a "web app" at reddit.com/prefs/apps and a descriptive `REDDIT_USER_AGENT`. New OAuth apps need approval under Reddit's Responsible Builder Policy.

## Credits

The frontend was first built with [Shubham Kapoor](https://github.com/shubhamk0205) as a separate repository. It now lives in `client/`, and the project is maintained by Lakshya Bagani.
