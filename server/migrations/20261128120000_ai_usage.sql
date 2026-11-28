-- AI usage (added with the server-side content engine). One row per
-- platform drafted, regenerated or rewritten. Rows are reserved before the
-- model is called, so concurrent requests cannot exceed a plan's daily
-- allowance, then marked done (with token counts) or failed (not counted).
-- Purely additive: no existing table changes.

-- CreateTable
CREATE TABLE "public"."AIUsage" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "kind" TEXT NOT NULL,
    "platform" TEXT NOT NULL,
    "status" TEXT NOT NULL DEFAULT 'reserved',
    "provider" TEXT,
    "model" TEXT,
    "promptVersion" TEXT,
    "calls" INTEGER NOT NULL DEFAULT 0,
    "promptTokens" INTEGER NOT NULL DEFAULT 0,
    "completionTokens" INTEGER NOT NULL DEFAULT 0,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "finishedAt" TIMESTAMP(3),

    CONSTRAINT "AIUsage_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE INDEX "AIUsage_userId_createdAt_idx" ON "public"."AIUsage"("userId", "createdAt");

-- AddForeignKey
ALTER TABLE "public"."AIUsage" ADD CONSTRAINT "AIUsage_userId_fkey" FOREIGN KEY ("userId") REFERENCES "public"."User"("id") ON DELETE CASCADE ON UPDATE CASCADE;
