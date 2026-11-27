/*
  Warnings:

  - Added the required column `accessToken` to the `linkedinData` table without a default value. This is not possible if the table is not empty.

*/
-- AlterTable
ALTER TABLE "public"."linkedinData" ADD COLUMN     "accessToken" TEXT NOT NULL;
