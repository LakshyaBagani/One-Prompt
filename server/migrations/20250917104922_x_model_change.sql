/*
  Warnings:

  - A unique constraint covering the columns `[refreshToken]` on the table `TwitterAccessToken` will be added. If there are existing duplicate values, this will fail.
  - Added the required column `refreshToken` to the `TwitterAccessToken` table without a default value. This is not possible if the table is not empty.

*/
-- AlterTable
ALTER TABLE "public"."TwitterAccessToken" ADD COLUMN     "refreshToken" TEXT NOT NULL;

-- CreateIndex
CREATE UNIQUE INDEX "TwitterAccessToken_refreshToken_key" ON "public"."TwitterAccessToken"("refreshToken");
