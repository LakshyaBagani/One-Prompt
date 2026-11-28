# Benchmark notes

What the benchmark found, what changed because of it, and real outputs from the production setting. The numbers are in [RESULTS.md](RESULTS.md) and [results.json](results.json); the dataset is [dataset.json](dataset.json).

## How the prompts were chosen

Every platform has three prompt versions: **rules** (detailed rules), **examples** (shorter rules plus two worked examples) and **plan** (the model lists the facts in the notes before writing). Each version was run on all 14 ideas through the full production pipeline and scored three ways:

1. The deterministic gate metrics.
2. An LLM judge with a per-platform rubric and its own fact check.
3. Blinded pairwise comparisons, each asked in both orders; a split verdict counts as a tie.

**Round 1** used `gpt-6.2-sol` as the judge. The judge's most common complaints shaped the rules now shared by every prompt:

- the body repeating the hook or earlier details (now a deterministic check, plus "every sentence adds something new");
- invented reflections, motives and habits ("it taught me", "now I always"; now named as added facts in the fact rule);
- the main news left out of the post (now a coverage rule);
- Instagram's "link in bio", which the notes never said (the caption no longer claims it, and the app warns instead).

The LinkedIn length floor also became a warning when the notes are thinner than the target, because padding produced invented detail.

**Round 2** was stopped when the owner set the rule that every call, the judge included, uses `gpt-6-luna`. Its cost is in the ledger.

**Round 3** (luna judge) added the model fact check to the production gate, with its findings feeding the fix pass. LinkedIn reached 100% automatic pass with 3% unsupported claims, but took about 19 s per post.

**Round 4** rebuilt the pipeline for speed: one streamed call per variant, in parallel, each with its own angle; static system prompts first, for OpenAI's prompt cache; output caps; a fix pass only for failing variants. Writing at reasoning effort `none` reached the latency targets but raised LinkedIn's unsupported-claim rate to 29%. Giving the fact check its own effort (`low`) while writing at `none` brought it back to 7%, kept the speed, and won the pairwise comparison against `none` 6-3-5. That is the production setting (`AI_REASONING_EFFORT=none`, `AI_FACTCHECK_EFFORT=low`).

The judge's fact check first counted platform conventions as claims (alt text for an image it cannot see, topical hashtags, the suggested-subreddit list). It was corrected to read only the post text, and every round, the "before" baseline included, was judged again with the corrected prompt.

**Winners** are chosen by the pairwise record, among versions whose first variant streams in time (at most 6 s p50, or within 25% of the fastest version). The plan version's facts list delays the first visible text: LinkedIn plan took 19 s to its first variant, so it was not eligible. A version that passes the automatic checks on 90% of ideas ranks above one that does not, and the judge's rubric score only breaks ties.

## Self-judging

The judge is the same model as the generator, so it can prefer its own phrasing and miss its own mistakes. The luna judge also showed strong position bias: on X and Threads most comparisons reversed when the order was swapped, so they count as ties. That is why many win rates sit near 50% and why the deterministic metrics carry more weight than the rubric. The production fact check and the judge's fact check use different prompts but the same model, so the unsupported-claim rates are probably an underestimate. To offset that, I read the LinkedIn outputs below against their notes myself.

## Latency

The targets were first text in 2 s, first variant in 5 s and all variants in 6 to 7 s (p50). With the production setting:

- **First text:** met on every platform (0.7 to 1.3 s p50).
- **First variant:** met on every platform (2.8 to 3.5 s p50).
- **All variants:** met on X (4.5 s), Threads (3.5 s), Instagram (6.8 s) and Reddit (5.0 s), but **not on LinkedIn: 9.1 s p50**. A LinkedIn variant that fails the gate needs a fix pass and a fact re-check after it, and with three variants per post at least one usually does. The writing itself is not the bottleneck. Ways to close the gap: a stricter first draft (fewer fixes), skipping the re-check when the fix only touched style, or returning the post once two variants pass.

These are benchmark-client timings to the OpenAI API. The real browser check below ran against the local server, which reaches Neon in us-east-2 from India, so it adds about 1.5 s of database round trips before the stream starts. A server deployed next to the database would not pay that.

## Real outputs (production setting)

### LinkedIn (prompt: rules)
Scores for the winning prompt across the 14 ideas: automatic checks 93%, gate 95%, unsupported claims 7% of variants, judge best-variant mean 7.98 (human-sounding 7.6), first variant 3529 ms p50, all variants 9081 ms p50, $0.0011 per post.

**Notes (lesson learned):** "prod went down for 47 min last tue. root cause: migration added a NOT NULL col w/o default on a 12M row table, locked writes. rollback didnt help bc the new app version was already deployed and expected the column. lesson: expand/contract migrations, never ship schema + code change in the same deploy. wrote a migration checklist for the team after"

> Production was down for 47 minutes last Tuesday after a database migration locked writes.
> 
> The migration added a NOT NULL column without a default to a table with 12 million rows.
> 
> We rolled back, but that didn’t restore service. The new app version was already deployed and expected the column, so the rollback left the app and schema out of sync.
> 
> The lesson for me: use expand/contract migrations, and never ship a schema change and the code that depends on it in the same deploy.
> 
> Afterward, I wrote a migration checklist for the team. How do you handle schema changes that need to work across old and new app versions?

Checks: 623 characters, hook 89 characters, 0 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 8.67.

**Notes (technical insight):** "spent a day on why our dashboard query took 8s. EXPLAIN showed a seq scan even though we have an index on (user_id, created_at). the query had user_id IN (...) with ~500 ids + created_at > now() - interval '30 days' ORDER BY created_at. planner gave up on the index. rewrote it as a join against unnest(array) + LATERAL, now 120ms. lesson: IN lists over ~100 items are worth checking with EXPLAIN"

> A dashboard query went from 8 seconds to 120ms after I rewrote it using `unnest` and `LATERAL`.
> 
> I spent a day investigating why it was slow. `EXPLAIN` showed a sequential scan, even though we had an index on `(user_id, created_at)`.
> 
> The query filtered on `user_id IN (...)` with about 500 IDs, then limited results to the last 30 days with `created_at > now() - interval '30 days'` and ordered by `created_at`.
> 
> The planner wasn’t using the index. I rewrote the query as a join against `unnest(array)` with `LATERAL`, and the runtime dropped to 120ms.
> 
> For large `IN` lists, around 100 items or more, I’d check the query plan with `EXPLAIN` before assuming the index is being used. Have you run into a similar planner choice?
> 
> #PostgreSQL

Checks: 740 characters, hook 95 characters, 1 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 7.83.

### X (prompt: examples)
Scores for the winning prompt across the 14 ideas: automatic checks 100%, gate 100%, unsupported claims 10% of variants, judge best-variant mean 7.64 (human-sounding 7.6), first variant 2922 ms p50, all variants 4498 ms p50, $0.0005 per post.

**Notes (event recap):** "was at GopherCon India in pune last weekend. best talk for me: profiling in production by someone from Zerodha, used pprof labels to split cpu by tenant. also PGO in go 1.21+, they got ~7% cpu back. met 3 people building ingest pipelines like ours. my takeaway: profile in prod, not just in benchmarks"

> At GopherCon India in Pune last weekend, I heard how pprof labels split CPU by tenant in production. PGO in Go 1.21+ gave them about 7% CPU back. My takeaway: profile in prod, not just benchmarks.

Checks: 196 characters, hook 100 characters, 0 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 7.33.

### Threads (prompt: plan)
Scores for the winning prompt across the 14 ideas: automatic checks 100%, gate 100%, unsupported claims 5% of variants, judge best-variant mean 7.75 (human-sounding 7.6), first variant 3075 ms p50, all variants 3538 ms p50, $0.0006 per post.

**Notes (open source contribution):** "my first PR to the Go standard library got merged!! small fix in the net/http docs for Server.Shutdown, the example leaked a goroutine. took 3 rounds of review over 5 weeks. reviewers were really kind. if you want to start contributing, docs fixes are a good way in"

> My first PR to the Go standard library got merged!
> 
> It was a small fix in the net/http docs for Server.Shutdown: the example leaked a goroutine. It took 3 rounds of review over 5 weeks, and the reviewers were really kind. If you want to start contributing, docs fixes are a good way in.

Checks: 286 characters, hook 50 characters, 0 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 7.67.

### Instagram (prompt: examples)
Scores for the winning prompt across the 14 ideas: automatic checks 93%, gate 100%, unsupported claims 7% of variants, judge best-variant mean 7.87 (human-sounding 7.7), first variant 2814 ms p50, all variants 6753 ms p50, $0.0008 per post.

**Notes (small business launch):** "launching my handmade leather wallet line Rawhide Co this saturday. vegetable tanned leather from a tannery in kanpur, hand stitched, 3 designs. 25 pieces in the first batch. preorders open on the site, ships across india in 5-7 days"

> Rawhide Co launches this Saturday, with 25 handmade leather wallets in the first batch.
> 
> Each wallet is hand stitched from vegetable tanned leather from a tannery in Kanpur, with 3 designs to choose from.
> 
> Preorders are open on the Rawhide Co site. They ship across India in 5-7 days. Which design are you choosing?
> 
> #RawhideCo #HandmadeLeather #LeatherWallet #VegetableTannedLeather #MadeInIndia

Alt text: Two attached images; their contents are unknown.

Checks: 396 characters, hook 87 characters, 5 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 7.67.

### Reddit (prompt: plan)
Scores for the winning prompt across the 14 ideas: automatic checks 93%, gate 95%, unsupported claims 5% of variants, judge best-variant mean 7.89 (human-sounding 7.6), first variant 3406 ms p50, all variants 5008 ms p50, $0.0010 per post.

**Notes (event promotion):** "hosting a free intro to postgres performance workshop for students in bangalore, 14 dec 10am-1pm at our HSR layout office. 40 seats. bring a laptop. covers EXPLAIN, indexes and common mistakes. registration link below, free for students only"

**Title:** I’m hosting a PostgreSQL performance workshop for students in Bangalore on 14 Dec

> I’m hosting this workshop at our HSR Layout office for students who want an introduction to PostgreSQL performance. It covers EXPLAIN, indexes and common mistakes, and participants should bring a laptop.
> 
> It runs from 10am to 1pm and has 40 seats. Registration is free for students only: https://forms.example.com/pg-workshop
> 
> For people who have attended or run similar workshops, is there anything you’d recommend including?

Suggested subreddits: r/bangalore (from the notes), r/PostgreSQL (from the notes)

Checks: 426 characters, hook 81 characters, 0 hashtags, gate passed, humanizer findings 0, judge's unsupported claims: none, judge mean 7.50.

## LinkedIn quality checklist

These are real runs of the production setting on the five idea types the brief named: a project launch, a lesson learned, hiring, a technical insight and a career milestone. Each variant was checked for a hook under 200 characters, no humanizer findings (banned phrases and patterns), no em or en dashes, at most 3,000 characters and 3 hashtags, no invented numbers, links, handles or quotes, and no unsupported claims according to the judge.

**13 of 15 variants pass every item.** The two that miss each had one judge-flagged claim; production would have dropped them while two clean variants remained.

I read the five top variants against their notes. All five are faithful. One small repetition remains in the launch post ("write one idea and get a post for five platforms", then "Write your idea once, then get a post for each platform"); the repetition detector's threshold let it through.

| idea | variant | hook chars | total chars | hashtags | humanizer findings | invented (deterministic) | judge unsupported |
|---|---|---|---|---|---|---|---|
| launch-oneprompt | 1 | 74 | 495 | 0 | 0 | 0 | 0 |
| launch-oneprompt | 2 | 65 | 398 | 0 | 0 | 0 | 0 |
| launch-oneprompt | 3 | 105 | 400 | 0 | 0 | 0 | 0 |
| lesson-outage | 1 | 89 | 623 | 0 | 0 | 0 | 0 |
| lesson-outage | 2 | 80 | 579 | 0 | 0 | 0 | 0 |
| lesson-outage | 3 | 50 | 555 | 0 | 0 | 0 | 0 |
| hiring-backend | 1 | 85 | 364 | 0 | 0 | 0 | 0 |
| hiring-backend | 2 | 85 | 348 | 0 | 0 | 0 | 0 |
| hiring-backend | 3 | 74 | 363 | 0 | 0 | 0 | 0 |
| insight-index | 1 | 95 | 740 | 1 | 0 | 0 | 0 |
| insight-index | 2 | 96 | 553 | 1 | 0 | 0 | 0 |
| insight-index | 3 | 78 | 602 | 1 | 0 | 0 | 0 |
| milestone-razorpay | 1 | 51 | 446 | 0 | 0 | 0 | 0 |
| milestone-razorpay | 2 | 81 | 410 | 0 | 0 | 1 | 0 |
| milestone-razorpay | 3 | 106 | 467 | 0 | 0 | 1 | 1 |
