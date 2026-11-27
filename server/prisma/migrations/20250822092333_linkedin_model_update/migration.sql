/*
  Warnings:

  - Made the column `urn` on table `linkedinData` required. This step will fail if there are existing NULL values in that column.

*/
-- AlterTable
ALTER TABLE "public"."linkedinData" ALTER COLUMN "urn" SET NOT NULL;
