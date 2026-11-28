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
- **Content creation:** all of it runs on the server (see [AI content engine](#ai-content-engine)). The browser sends the user's idea and options and renders the variants that come back; no prompt, AI key or provider call is in the client bundle.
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

Without SMTP credentials you can still sign up locally: set `DEV_LOG_EMAIL_CODES=true` and the verification code and password-reset links are written to the server log instead of being emailed. The server refuses that flag when `NODE_ENV=production`. With neither, the server does not pretend: sign-up, `/auth/otp` and password reset by email answer 503 with a message saying email verification isn't available yet, no account is created, and `GET /auth/options` reports it so the sign-up page can say so before anyone fills it in. Existing accounts still sign in.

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
| `OPENROUTER_API_KEY`, `OPENROUTER_MODEL`, `OPENAI_API_KEY`, `OPENAI_MODEL` | AI provider. OpenAI `gpt-6-luna` is the model for every generator, fix pass, fact check and rewrite (`OPENAI_MODEL` can change it, but the prompts were tuned and benchmarked on luna). OpenRouter is used first when `OPENROUTER_API_KEY` is set. |
| `AI_REASONING_EFFORT`, `AI_FACTCHECK_EFFORT`, `AI_TIMEOUT`, `AI_MAX_RETRIES` | Reasoning effort for writing and fix passes (default `none`) and for the fact check (default `low`), both chosen by the benchmark (`default` leaves it to the model); timeout per model call (60s); retries of temporary provider failures (2). |
| `AI_DAILY_LIMIT_FREE`, `AI_DAILY_LIMIT_PRO` | AI drafts per user in a rolling 24 hours for the FREE (30) and PROFESSIONAL (300) plans; other plans are not capped. Each platform drafted, regenerated or rewritten counts as one. |
| `SCHEDULER_*`, `MAINTENANCE_INTERVAL` | Scheduler tick, batch size, retry attempts; token maintenance interval. |
| `AUTH_RATE_LIMIT_PER_MINUTE`, `AI_RATE_LIMIT_PER_MINUTE` | In-memory rate limits per instance. The AI limit is per user and counts one unit per platform in a request. |

Every OAuth redirect URI points at the frontend's `/dashboard`; the client sends the code and `state` back to `/access/<platform>/token`. A platform without a client ID is reported as `configured: false` by `GET /access/general/connections`, and the dashboard shows it as not available yet instead of sending the user to the provider.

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

## AI content engine

Everything that writes or changes post text is in [`server/internal/ai`](server/internal/ai). Each platform has its own generator with its own prompt, strict JSON schema and quality gate: [`linkedin.go`](server/internal/ai/linkedin.go), [`x.go`](server/internal/ai/x.go), [`threads.go`](server/internal/ai/threads.go), [`instagram.go`](server/internal/ai/instagram.go) and [`reddit.go`](server/internal/ai/reddit.go).

**Inputs.** The idea or notes (the only source of facts), plus optional tone (`professional`, `conversational`, `storytelling`, `bold`), audience, goal (`lesson`, `announce`, `hire`, `promote`, `discussion`), length (`short`, `standard`, `long`), emoji on or off, links, attached image counts and subreddits.

**Output.** 2 or 3 variants per platform with different angles. Each has `angle`, `why` (one line on why the angle works), `hook`, `body`, `hashtags`, `firstComment`, `text` (the post exactly as it would be published), `charCount` and the gate's `checks`. Some fields belong to one platform: `thread` (X thread or Threads chain), `altText` and `hashtagPlacement` (Instagram), and `title` and `subreddits` (Reddit, flagged as suggestions unless they came from the notes).

**Pipeline.** Every step uses `gpt-6-luna`. Each variant is its own model call, and the calls run in parallel, each with a different angle (for LinkedIn: news first, problem first, a concrete detail first). The system prompt is static and comes first, so OpenAI's automatic prompt caching applies to the calls; each reply has an output cap. For each variant:

1. Generate with the platform prompt and schema. The schema lists the visible text first (hook, then body), so it streams to the browser as it is written.
2. Run the gate: deterministic checks, plus a model fact check that lists any claim the notes do not support.
3. Only if the variant fails, run one fix pass with the exact problems (unsupported claims included) and the humanize rewrite rules (keep every fact, add none). Re-check the facts when the draft had unsupported claims, and keep the rewrite only if it scores no worse.
4. Apply the deterministic fixes (dashes, markdown, extra hashtags, links moved to the first comment, a hook split at a sentence, text fitted at sentence boundaries), so nothing over a platform limit is ever returned. Then send the variant without waiting for the others.

When every variant is done, the ones that still make an unsupported claim are dropped while two clean ones remain, and the rest are sorted best first.

**Platform rules.**

| Platform | Rules |
|---|---|
| LinkedIn | Hook under 200 characters, shown before "…see more". Paragraphs of one to three sentences, a real question or a next step at the end, 0 to 3 hashtags. Links go in the first comment, returned separately. About 900 to 1,600 characters for "standard", never more than 3,000. |
| X | One standalone post within 280 (weighted: a URL counts 23, an emoji 2) and at most two hashtags. When the notes are long, also a numbered thread with each post within 280. |
| Threads | Up to 500 characters, conversational, at most one topic tag, optionally a short chain of follow-up posts. |
| Instagram | First line under 125 characters (shown before "more"), 3 to 8 hashtags in the caption or the first comment, and alt text. Warns when no image is attached (posting needs one) or when a link would not be clickable. |
| Reddit | A plain title (300 maximum), a community-style body with no hashtags or marketing phrases, self-promotion disclosed, and suggested subreddits. |

**Gate.** All platforms share three checks:

- The humanizer detectors in [`internal/ai/humanize`](server/internal/ai/humanize), built from the humanizer skill: not-X-but-Y contrasts, one-line closers, dramatic fragments, sayings that sound deep, staged openers ("I'm excited to announce"), arguing with no one, forced triads, repeated openings, em and en dashes, stock and hype words ("game-changer", "delve", "unlock", "elevate", "in today's fast-paced world"…), inflated significance, sales language, borrowed authority, bold and labels, headings, unwanted emoji, chatbot residue and more. Strong patterns fail a draft on one sighting; weak ones only when two appear together. Anything the writer's own notes contain is never flagged.
- Fact checks: numbers, links, @handles and quotes that are not in the notes (deterministic), and the model fact check for everything else (added results, causes, feelings, habits, people, features).
- Repetition (the body restating the hook) and engagement bait ("Agree?", "Comment YES").

**API.**

| Endpoint | Body | Returns |
|---|---|---|
| `POST /ai/generate/stream` | the `/ai/generate` body, plus `kind: "regenerate"` and `avoidHooks` for new variants | Server-sent events: `delta` (`{platform, index, text}`, the visible text so far), `variant` (`{platform, index, variant}` once it has passed the gate), `result` (every variant of a platform), `error`, and finally `done` (`{aiQuota, errors}`). The compose screen uses this endpoint. Validation, rate-limit and quota errors come back as JSON before the stream starts. |
| `POST /ai/generate` | `{idea, platforms[], tone?, audience?, goal?, length?, emoji?, links?, imageCounts?, subreddits?}` | `{results: {platform: {variants, warnings, promptVersion, model, …}}, errors, aiQuota}`. One platform failing does not fail the others. |
| `POST /ai/regenerate` | `{platform, idea, …options, avoidHooks?}` | `{result, aiQuota}` with new angles and hooks |
| `POST /ai/rewrite` | `{platform, action, draft: {text, title?}, idea?, …options}` with action `shorter`, `punchier`, `personal` or `professional` | `{result, aiQuota}`. Facts in the edited draft count as the writer's own. |
| `POST /ai/draft` | `{prompt, platform}` | the original `{content, provider, model}` (plus `title` and `body` for Reddit), now with `variants` |

**Limits and quota.** Calls are retried on network errors, 408, 409, 429 and 5xx, with exponential backoff and jitter, and `Retry-After` is honoured. Each attempt has a timeout and the whole request has a deadline. A per-user rate limit applies to AI calls. Each request reserves one AI draft per platform in an `AIUsage` row before calling the model, holding a lock on the user row, so concurrent requests cannot exceed the plan's daily allowance. Failed drafts are released and do not count, and the token counts are recorded. `GET /auth/me` returns the allowance as `aiQuota`, next to the post `quota`.

**Benchmark.** The production prompt for each platform was chosen with the harness in [`server/internal/ai/bench`](server/internal/ai/bench), which makes real model calls and is never run by `go test`. It covers 14 messy notes in [`dataset.json`](server/internal/ai/bench/dataset.json) and three prompt versions per platform (rules, few-shot examples, and plan then write). Each version gets the automatic gate metrics, an LLM judge with a per-platform rubric and a fact check, and blinded pairwise comparisons, each asked in both orders. Everything uses `gpt-6-luna`, the judge included, so the pairwise method and the deterministic metrics carry the decision; RESULTS.md explains the self-judging limits. Spend is metered per call into a ledger. Results and costs are in [`RESULTS.md`](server/internal/ai/bench/RESULTS.md) and [`results.json`](server/internal/ai/bench/results.json), with the reasoning and sample outputs in [`NOTES.md`](server/internal/ai/bench/NOTES.md).

```sh
cd server
make bench              # gen, judge, pairwise and report; outputs cached in internal/ai/bench/out
go run ./internal/ai/bench -stage try -platforms linkedin -ideas lesson-outage   # one quick look
```

## Deployment

| Part | Where | Settings |
|---|---|---|
| API | Render web service `one-prompt-api`, [one-prompt-api.onrender.com](https://one-prompt-api.onrender.com/health) | Native Go runtime, root directory `server`, build `go build -trimpath -ldflags='-s -w' -o bin/api ./cmd/api`, start `./bin/api`, health check `/health`, free plan in Ohio, auto-deploys from `main`. Pending migrations run at startup over `DIRECT_URL`. |
| Web app | Vercel project `one-prompt`, [one-prompt-theta.vercel.app](https://one-prompt-theta.vercel.app) | Vite, root directory `client`, `VITE_API_BASE_URL=https://one-prompt-api.onrender.com`; [`client/vercel.json`](client/vercel.json) rewrites every path to the SPA. Deploys from `main`. |

The API runs with `NODE_ENV=production`, `CORS_ORIGINS` and `CLIENT_URL` set to the Vercel origin, `PUBLIC_BASE_URL` set to the Render URL, `TRUST_PROXY=true`, and every platform's redirect URI set to `https://one-prompt-theta.vercel.app/dashboard`, which is the URI to register in each platform's developer app. A platform starts working once its client ID and secret are added on Render; until then it shows as not available yet. Sign-up opens once the SMTP settings are added. The free instance sleeps after 15 minutes without traffic, and scheduled posts are only published while it is awake.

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
| Auth | `POST /auth/signup`, `/auth/login`, `/auth/logout`, `/auth/otp`, `/auth/verifyOTP`, `/auth/resetPassword`; `GET /auth/me` (profile and plan quota); `GET /auth/options` (whether sign-up and reset by email are available) |
| Connections | `GET /access/<platform>/login` (redirect), `GET /access/<platform>/token`, `GET /access/<platform>/status`, `DELETE /access/<platform>/disconnect`, `GET /access/general/connections` |
| Publish now | `POST /access/linkedin/textShare`, `/access/linkedin/imgVideoShare`, `/access/twitter/shareTweet`, `/access/twitter/shareImgWithTweet`, `/access/threads/share`, `/access/instagram/share`, `/access/reddit/share` |
| Scheduling | `POST /access/general/schedule`; `GET /access/general/scheduled`; `GET`, `PATCH`, `DELETE /access/general/scheduled/{id}` |
| Drafts | `POST /access/general/drafts` `{platform, text, title?, subreddit?}`: kept with the scheduled posts as status `draft` (listed by `/scheduled`, deleted with `DELETE /scheduled/{id}`), never published by the scheduler, no connected account needed, attachments not kept, up to 100 per user |
| History and plan | `GET /access/general/allPosts`, `POST /access/general/updatePostCount` |
| AI | `POST /ai/generate`, `/ai/regenerate`, `/ai/rewrite`; `POST /ai/draft` `{prompt, platform}` (the original single-draft contract) |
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
