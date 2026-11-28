-- Scheduled posts (added with the Go server). Purely additive: no existing
-- table or column changes, so a database created by Prisma keeps working.
--
-- Rows move scheduled -> publishing -> published | failed. The scheduler
-- claims due rows with SELECT ... FOR UPDATE SKIP LOCKED, so each row is
-- published by exactly one instance.

-- CreateTable
CREATE TABLE "public"."ScheduledPost" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "platform" TEXT NOT NULL,
    "text" TEXT NOT NULL DEFAULT '',
    "title" TEXT,
    "subreddit" TEXT,
    "scheduledAt" TIMESTAMP(3) NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'scheduled',
    "attempts" INTEGER NOT NULL DEFAULT 0,
    "nextAttemptAt" TIMESTAMP(3) NOT NULL,
    "lockedAt" TIMESTAMP(3),
    "lastError" TEXT,
    "publishedAt" TIMESTAMP(3),
    "postId" TEXT,
    "shareId" INTEGER,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "ScheduledPost_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "public"."ScheduledPostMedia" (
    "id" SERIAL NOT NULL,
    "scheduledPostId" INTEGER NOT NULL,
    "position" INTEGER NOT NULL,
    "filename" TEXT NOT NULL,
    "mimeType" TEXT NOT NULL,
    "data" BYTEA NOT NULL,

    CONSTRAINT "ScheduledPostMedia_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE INDEX "ScheduledPost_status_nextAttemptAt_idx" ON "public"."ScheduledPost"("status", "nextAttemptAt");

-- CreateIndex
CREATE INDEX "ScheduledPost_userId_idx" ON "public"."ScheduledPost"("userId");

-- CreateIndex
CREATE INDEX "ScheduledPostMedia_scheduledPostId_idx" ON "public"."ScheduledPostMedia"("scheduledPostId");

-- AddForeignKey
ALTER TABLE "public"."ScheduledPost" ADD CONSTRAINT "ScheduledPost_userId_fkey" FOREIGN KEY ("userId") REFERENCES "public"."User"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "public"."ScheduledPost" ADD CONSTRAINT "ScheduledPost_shareId_fkey" FOREIGN KEY ("shareId") REFERENCES "public"."UserShare"("id") ON DELETE SET NULL ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "public"."ScheduledPostMedia" ADD CONSTRAINT "ScheduledPostMedia_scheduledPostId_fkey" FOREIGN KEY ("scheduledPostId") REFERENCES "public"."ScheduledPost"("id") ON DELETE CASCADE ON UPDATE CASCADE;
