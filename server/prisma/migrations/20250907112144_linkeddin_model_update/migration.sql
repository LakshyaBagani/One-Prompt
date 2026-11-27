/*
  Warnings:

  - You are about to drop the `UserAccessToken` table. If the table is not empty, all the data it contains will be lost.

*/
-- DropTable
DROP TABLE "public"."UserAccessToken";

-- CreateTable
CREATE TABLE "public"."LinkedinAccessToken" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "accessToken" TEXT NOT NULL,
    "valid" BOOLEAN NOT NULL DEFAULT true,
    "generatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "expiresAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "LinkedinAccessToken_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE UNIQUE INDEX "LinkedinAccessToken_userId_key" ON "public"."LinkedinAccessToken"("userId");

-- CreateIndex
CREATE UNIQUE INDEX "LinkedinAccessToken_accessToken_key" ON "public"."LinkedinAccessToken"("accessToken");
