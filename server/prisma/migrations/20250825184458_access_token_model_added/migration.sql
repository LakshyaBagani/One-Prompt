/*
  Warnings:

  - You are about to drop the column `accessToken` on the `linkedinData` table. All the data in the column will be lost.

*/
-- AlterTable
ALTER TABLE "public"."linkedinData" DROP COLUMN "accessToken";

-- CreateTable
CREATE TABLE "public"."UserAccessToken" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "accessToken" TEXT NOT NULL,

    CONSTRAINT "UserAccessToken_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE UNIQUE INDEX "UserAccessToken_accessToken_key" ON "public"."UserAccessToken"("accessToken");
