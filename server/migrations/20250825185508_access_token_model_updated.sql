/*
  Warnings:

  - A unique constraint covering the columns `[userId]` on the table `UserAccessToken` will be added. If there are existing duplicate values, this will fail.

*/
-- CreateIndex
CREATE UNIQUE INDEX "UserAccessToken_userId_key" ON "public"."UserAccessToken"("userId");
