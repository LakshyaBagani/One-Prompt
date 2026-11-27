-- CreateTable
CREATE TABLE "public"."userShare" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "text" TEXT NOT NULL,

    CONSTRAINT "userShare_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE UNIQUE INDEX "userShare_userId_key" ON "public"."userShare"("userId");
