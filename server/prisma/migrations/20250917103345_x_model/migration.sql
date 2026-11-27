-- CreateTable
CREATE TABLE "public"."TwitterAccessToken" (
    "id" SERIAL NOT NULL,
    "userId" INTEGER NOT NULL,
    "accessToken" TEXT NOT NULL,
    "valid" BOOLEAN NOT NULL DEFAULT true,
    "generatedAt" TIMESTAMP(3) NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "expiresAt" TIMESTAMP(3) NOT NULL,

    CONSTRAINT "TwitterAccessToken_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE UNIQUE INDEX "TwitterAccessToken_userId_key" ON "public"."TwitterAccessToken"("userId");

-- CreateIndex
CREATE UNIQUE INDEX "TwitterAccessToken_accessToken_key" ON "public"."TwitterAccessToken"("accessToken");
