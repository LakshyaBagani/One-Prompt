/*
  Warnings:

  - A unique constraint covering the columns `[userId]` on the table `linkedinData` will be added. If there are existing duplicate values, this will fail.
  - Added the required column `userId` to the `linkedinData` table without a default value. This is not possible if the table is not empty.

*/
-- AlterTable
ALTER TABLE "public"."linkedinData" ADD COLUMN     "userId" INTEGER NOT NULL;

-- CreateIndex
CREATE UNIQUE INDEX "linkedinData_userId_key" ON "public"."linkedinData"("userId");
