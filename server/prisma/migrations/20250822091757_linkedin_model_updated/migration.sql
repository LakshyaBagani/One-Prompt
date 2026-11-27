/*
  Warnings:

  - A unique constraint covering the columns `[urn]` on the table `linkedinData` will be added. If there are existing duplicate values, this will fail.

*/
-- CreateIndex
CREATE UNIQUE INDEX "linkedinData_urn_key" ON "public"."linkedinData"("urn");
