import axios from "axios";
import { Request, Response } from "express";
import prisma from "../config/db";
import https from "https";
import { AuthRequest } from "../middleware/protectRoute";

export const redirectToXAuth = async (req: Request, res: Response) => {
  const client_id = process.env.X_CLIENT_ID;
  const redirect_uri = process.env.X_REDIRECT_URI;
  const scope = encodeURIComponent(
    "tweet.read tweet.write users.read like.read like.write retweet.read retweet.write offline.access"
  );
  const state = Math.random().toString(36).substring(2);

  const authUrl = `https://twitter.com/i/oauth2/authorize?response_type=code&client_id=${client_id}&redirect_uri=${redirect_uri}&scope=${scope}&state=${state}`;

  res.redirect(authUrl);
};

export const generateAccessToken = async (req: AuthRequest, res: Response) => {
  const { code } = req.query;
  const userId = req.userId;
  try {
    if (!userId) {
      return res
        .status(404)
        .send({ success: false, message: "User not found" });
    }

    if (!code || typeof code !== "string") {
      return res
        .status(400)
        .send({ success: false, message: "Missing authorization code" });
    }

    const response = await axios.post(
      "https://api.twitter.com/2/oauth2/token",
      new URLSearchParams({
        client_id: process.env.X_CLIENT_ID as string,
        client_secret: process.env.X_CLIENT_SECRET as string,
        grant_type: "authorization_code",
        code,
        redirect_uri: process.env.X_REDIRECT_URI as string,
      }),
      {
        headers: {
          "Content-Type": "application/x-www-form-urlencoded",
        },
      }
    );

    console.log("Response", response.data);

    const accessToken = response.data.access_token;
    const refreshToken = response.data.refresh_token;
    const expiresAt = response.data.expires_in;

    const user = await prisma.twitterAccessToken.findUnique({
      where: { userId: userId },
    });

    if (user) {
      await prisma.twitterAccessToken.update({
        where: { userId: userId },
        data: {
          accessToken: accessToken,
          refreshToken: refreshToken,
          expiresAt: new Date(Date.now() + expiresAt * 1000),
        },
      });
      console.log("User exists");
    } else {
      await prisma.twitterAccessToken.create({
        data: {
          userId: userId,
          accessToken: accessToken,
          refreshToken: refreshToken,
          expiresAt: new Date(Date.now() + expiresAt * 1000),
        },
      });
      console.log("User not exists");
    }
    return res.status(200).send({ success: true, message: "Access token generated successfully" });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};

export const generateTokenFromRefreshToken = async (userId: number) => {
  const user = await prisma.twitterAccessToken.findUnique({
    where: { userId: userId },
  });

  const refreshToken = user?.refreshToken;

  if (!refreshToken) {
    throw new Error("Refresh token does not exist");
  }

  const response = await axios.post(
    "https://api.twitter.com/2/oauth2/token",
    new URLSearchParams({
      client_id: process.env.X_CLIENT_ID as string,
      client_secret: process.env.X_CLIENT_SECRET as string,
      grant_type: "refresh_token",
      refresh_token: refreshToken,
    }),
    {
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
    }
  );

  const updated = await prisma.twitterAccessToken.update({
    where: { userId: userId },
    data: {
      accessToken: response.data.access_token,
      refreshToken: response.data.refresh_token,
      expiresAt: new Date(Date.now() + response.data.expires_in * 1000),
      generatedAt: new Date(),
    },
  });

  return updated.accessToken;
};

export const shareTweet = async (req: AuthRequest, res: Response) => {
  try {
    const userId = req.userId;
    const { text } = req.body;
    const platform = "Twitter";

    const user = await prisma.twitterAccessToken.findUnique({
      where: { userId: userId },
    });

    const users = await prisma.user.findUnique({
      where: { id: userId },
    });

    if (!users) {
      return res
        .status(404)
        .send({ success: false, message: "User not found" });
    }

    if (users?.FreeCount > 3) {
      return res.status(400).send({ success: false, message: "Free post limit reached" });
    }

    if (!user) {
      return res
        .status(404)
        .send({ success: false, message: "User not found" });
    }

    let accessToken = await user?.accessToken;
    const expireAt = await user?.expiresAt;

    if (!accessToken) {
      return res
        .status(404)
        .send({ success: false, message: "Access token not found" });
    }

    if (!expireAt) {
      return res
        .status(404)
        .send({ success: false, message: "Expire time not found" });
    }

    if (new Date() >= user.expiresAt) {
      let accessTokens = await generateTokenFromRefreshToken(userId as number);
      accessToken = accessTokens as string;
    }

    if (!text || text.length > 280) {
      return res.status(400).send({ success: false, message: "Text must be 1-280 characters" });
    }

    const response = await axios.post(
      "https://api.twitter.com/2/tweets",
      { text },
      {
        headers: {
          Authorization: `Bearer ${accessToken}`,
          "Content-Type": "application/json",
        },
      }
    );

    await prisma.userShare.create({
      data: {
        userId: userId as number,
        text: text,
        platform,
        postId: response.data.id,
      },
    });

    return res.status(200).send({ success: true, data: response.data });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};

export const shareImgWithTweet = async (req: AuthRequest, res: Response) => {
  try {
    const userId = req.userId;
    const { text } = req.body;
    const platform = "Twitter";

    const user = await prisma.twitterAccessToken.findUnique({
      where: { userId: userId },
    });

    if (!user) {
      return res
        .status(404)
        .send({ success: false, message: "User not found" });
    }

    const users = await prisma.user.findUnique({
      where: { id: userId },
    });

    if (!users) {
      return res
        .status(404)
        .send({ success: false, message: "User not found" });
    }

    if (users?.FreeCount > 3) {
      return res.status(400).send({ success: false, message: "Free post limit reached" });
    }

    let accessToken = await user?.accessToken;
    const expireAt = await user?.expiresAt;

    if (!accessToken) {
      return res
        .status(404)
        .send({ success: false, message: "Access token not found" });
    }

    if (!expireAt) {
      return res
        .status(404)
        .send({ success: false, message: "Expire time not found" });
    }

    if (new Date() >= user.expiresAt) {
      let accessTokens = await generateTokenFromRefreshToken(userId as number);
      accessToken = accessTokens as string;
    }

    const files = req.files as Express.Multer.File[] | undefined;
    if (!files || files.length === 0) {
      return res
        .status(400)
        .send({ success: false, message: "No files provided" });
    }

    if (!text || text.length > 280) {
      return res.status(400).send({ success: false, message: "Text must be 1-280 characters" });
    }

    if (files.length > 4) {
      return res.status(400).send({
        success: false,
        message: "You can upload a maximum of 4 images",
      });
    }

    const allowedImageTypes = [
      "image/jpeg",
      "image/png",
      "image/gif",
      "image/webp",
    ];
    for (const f of files) {
      if (!allowedImageTypes.includes(f.mimetype)) {
        return res.status(400).send({
          success: false,
          message: "Only JPEG, PNG, GIF, and WebP images are allowed",
        });
      }
    }

    const mediaIds: string[] = [];
    for (const f of files) {
      const mediaData = f.buffer.toString("base64");
      const params = new URLSearchParams();
      params.append("media", mediaData);
      params.append("media_category", "tweet_image");

      const uploadResp = await axios.post(
        "https://upload.twitter.com/1.1/media/upload.json",
        params.toString(),
        {
          headers: {
            "Content-Type": "application/x-www-form-urlencoded",
            Authorization: `Bearer ${accessToken}`,
          },
        }
      );

      mediaIds.push(
        String(uploadResp.data.media_id_string || uploadResp.data.media_id)
      );
    }

    // Create tweet with media
    const tweetResp = await axios.post(
      "https://api.twitter.com/2/tweets",
      {
        text,
        media: {
          media_ids: mediaIds,
        },
      },
      {
        headers: {
          Authorization: `Bearer ${accessToken}`,
          "Content-Type": "application/json",
        },
      }
    );

    await prisma.userShare.create({
      data: {
        userId: userId as number,
        text: text,
        platform,
        postId: tweetResp.data.id,
      },
    });

    return res.status(200).send({ success: true, data: tweetResp.data });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};
