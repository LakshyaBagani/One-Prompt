# One-Prompt

Write a post once and publish it to your social accounts. One-Prompt connects LinkedIn and X (Twitter), lets you draft and edit posts, schedules them, and keeps a history of everything you have shared.

This repository holds the whole app:

| Folder | What it is | Stack |
|---|---|---|
| [`client/`](client) | Web app: compose, edit, schedule and review posts | React, TypeScript, Vite, Tailwind CSS, shadcn/ui, TanStack Query |
| [`server/`](server) | REST API: auth, OAuth connections to each platform, publishing, scheduled posts | Node.js, TypeScript, Express, Prisma, PostgreSQL, node-cron |

## Run it locally

You need Node.js 18 or newer and a PostgreSQL database.

**Server**

```sh
cd server
cp .env.example .env    # then fill in the database URL, JWT secret and OAuth keys
npm install
npx prisma migrate deploy
npm run build && npm start
```

**Client**

```sh
cd client
cp .env.example .env    # point it at the server URL
npm install
npm run dev
```

## Credits

The frontend was first built with [Shubham Kapoor](https://github.com/shubhamk0205) as a separate repository. It now lives in `client/`, and the project is maintained by Lakshya Bagani.

## How it fits together

- **Accounts:** the client signs users in through the server, which issues JWTs and verifies email with a one-time code.
- **Connections:** each social platform is connected with OAuth. The server stores the tokens and refreshes them when needed.
- **Publishing and history:** posts go out immediately or at a scheduled time, run by a cron job on the server. Results are recorded so the client can show post history.
