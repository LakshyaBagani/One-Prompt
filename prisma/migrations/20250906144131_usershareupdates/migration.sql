/*
  Warnings:

  - You are about to drop the `userShare` table. If the table is not empty, all the data it contains will be lost.

*/
-- DropTable
DROP TABLE "public"."userShare";

-- CreateTable
CREATE TABLE "public"."UserShare" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "text" TEXT NOT NULL,
    "createdAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "UserShare_pkey" PRIMARY KEY ("id")
);

-- AddForeignKey
ALTER TABLE "public"."UserShare" ADD CONSTRAINT "UserShare_userId_fkey" FOREIGN KEY ("userId") REFERENCES "public"."User"("id") ON DELETE RESTRICT ON UPDATE CASCADE;
