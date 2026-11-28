-- CreateTable
CREATE TABLE "public"."linkedinData" (
    "id" SERIAL NOT NULL,
    "urn" TEXT,
    "email" TEXT NOT NULL,
    "picture" TEXT,
    "name" TEXT,

    CONSTRAINT "linkedinData_pkey" PRIMARY KEY ("id")
);
