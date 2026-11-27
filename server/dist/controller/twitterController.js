"use strict";
var __awaiter = (this && this.__awaiter) || function (thisArg, _arguments, P, generator) {
    function adopt(value) { return value instanceof P ? value : new P(function (resolve) { resolve(value); }); }
    return new (P || (P = Promise))(function (resolve, reject) {
        function fulfilled(value) { try { step(generator.next(value)); } catch (e) { reject(e); } }
        function rejected(value) { try { step(generator["throw"](value)); } catch (e) { reject(e); } }
        function step(result) { result.done ? resolve(result.value) : adopt(result.value).then(fulfilled, rejected); }
        step((generator = generator.apply(thisArg, _arguments || [])).next());
    });
};
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
exports.shareImgWithTweet = exports.shareTweet = exports.generateTokenFromRefreshToken = exports.generateAccessToken = exports.redirectToXAuth = void 0;
const axios_1 = __importDefault(require("axios"));
const db_1 = __importDefault(require("../config/db"));
const redirectToXAuth = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    const client_id = process.env.X_CLIENT_ID;
    const redirect_uri = process.env.X_REDIRECT_URI;
    const scope = encodeURIComponent("tweet.read tweet.write users.read like.read like.write retweet.read retweet.write offline.access");
    const state = Math.random().toString(36).substring(2);
    const authUrl = `https://twitter.com/i/oauth2/authorize?response_type=code&client_id=${client_id}&redirect_uri=${redirect_uri}&scope=${scope}&state=${state}`;
    res.redirect(authUrl);
});
exports.redirectToXAuth = redirectToXAuth;
const generateAccessToken = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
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
        const response = yield axios_1.default.post("https://api.twitter.com/2/oauth2/token", new URLSearchParams({
            client_id: process.env.X_CLIENT_ID,
            client_secret: process.env.X_CLIENT_SECRET,
            grant_type: "authorization_code",
            code,
            redirect_uri: process.env.X_REDIRECT_URI,
        }), {
            headers: {
                "Content-Type": "application/x-www-form-urlencoded",
            },
        });
        console.log("Response", response.data);
        const accessToken = response.data.access_token;
        const refreshToken = response.data.refresh_token;
        const expiresAt = response.data.expires_in;
        const user = yield db_1.default.twitterAccessToken.findUnique({
            where: { userId: userId },
        });
        if (user) {
            yield db_1.default.twitterAccessToken.update({
                where: { userId: userId },
                data: {
                    accessToken: accessToken,
                    refreshToken: refreshToken,
                    expiresAt: new Date(Date.now() + expiresAt * 1000),
                },
            });
            console.log("User exists");
        }
        else {
            yield db_1.default.twitterAccessToken.create({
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
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.generateAccessToken = generateAccessToken;
const generateTokenFromRefreshToken = (userId) => __awaiter(void 0, void 0, void 0, function* () {
    const user = yield db_1.default.twitterAccessToken.findUnique({
        where: { userId: userId },
    });
    const refreshToken = user === null || user === void 0 ? void 0 : user.refreshToken;
    if (!refreshToken) {
        throw new Error("Refresh token does not exist");
    }
    const response = yield axios_1.default.post("https://api.twitter.com/2/oauth2/token", new URLSearchParams({
        client_id: process.env.X_CLIENT_ID,
        client_secret: process.env.X_CLIENT_SECRET,
        grant_type: "refresh_token",
        refresh_token: refreshToken,
    }), {
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
    });
    const updated = yield db_1.default.twitterAccessToken.update({
        where: { userId: userId },
        data: {
            accessToken: response.data.access_token,
            refreshToken: response.data.refresh_token,
            expiresAt: new Date(Date.now() + response.data.expires_in * 1000),
            generatedAt: new Date(),
        },
    });
    return updated.accessToken;
});
exports.generateTokenFromRefreshToken = generateTokenFromRefreshToken;
const shareTweet = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const userId = req.userId;
        const { text } = req.body;
        const platform = "Twitter";
        const user = yield db_1.default.twitterAccessToken.findUnique({
            where: { userId: userId },
        });
        const users = yield db_1.default.user.findUnique({
            where: { id: userId },
        });
        if (!users) {
            return res
                .status(404)
                .send({ success: false, message: "User not found" });
        }
        if ((users === null || users === void 0 ? void 0 : users.FreeCount) > 3) {
            return res.status(400).send({ success: false, message: "Free post limit reached" });
        }
        if (!user) {
            return res
                .status(404)
                .send({ success: false, message: "User not found" });
        }
        let accessToken = yield (user === null || user === void 0 ? void 0 : user.accessToken);
        const expireAt = yield (user === null || user === void 0 ? void 0 : user.expiresAt);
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
            let accessTokens = yield (0, exports.generateTokenFromRefreshToken)(userId);
            accessToken = accessTokens;
        }
        if (!text || text.length > 280) {
            return res.status(400).send({ success: false, message: "Text must be 1-280 characters" });
        }
        const response = yield axios_1.default.post("https://api.twitter.com/2/tweets", { text }, {
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/json",
            },
        });
        yield db_1.default.userShare.create({
            data: {
                userId: userId,
                text: text,
                platform,
                postId: response.data.id,
            },
        });
        return res.status(200).send({ success: true, data: response.data });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.shareTweet = shareTweet;
const shareImgWithTweet = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const userId = req.userId;
        const { text } = req.body;
        const platform = "Twitter";
        const user = yield db_1.default.twitterAccessToken.findUnique({
            where: { userId: userId },
        });
        if (!user) {
            return res
                .status(404)
                .send({ success: false, message: "User not found" });
        }
        const users = yield db_1.default.user.findUnique({
            where: { id: userId },
        });
        if (!users) {
            return res
                .status(404)
                .send({ success: false, message: "User not found" });
        }
        if ((users === null || users === void 0 ? void 0 : users.FreeCount) > 3) {
            return res.status(400).send({ success: false, message: "Free post limit reached" });
        }
        let accessToken = yield (user === null || user === void 0 ? void 0 : user.accessToken);
        const expireAt = yield (user === null || user === void 0 ? void 0 : user.expiresAt);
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
            let accessTokens = yield (0, exports.generateTokenFromRefreshToken)(userId);
            accessToken = accessTokens;
        }
        const files = req.files;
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
        const mediaIds = [];
        for (const f of files) {
            const mediaData = f.buffer.toString("base64");
            const params = new URLSearchParams();
            params.append("media", mediaData);
            params.append("media_category", "tweet_image");
            const uploadResp = yield axios_1.default.post("https://upload.twitter.com/1.1/media/upload.json", params.toString(), {
                headers: {
                    "Content-Type": "application/x-www-form-urlencoded",
                    Authorization: `Bearer ${accessToken}`,
                },
            });
            mediaIds.push(String(uploadResp.data.media_id_string || uploadResp.data.media_id));
        }
        // Create tweet with media
        const tweetResp = yield axios_1.default.post("https://api.twitter.com/2/tweets", {
            text,
            media: {
                media_ids: mediaIds,
            },
        }, {
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/json",
            },
        });
        yield db_1.default.userShare.create({
            data: {
                userId: userId,
                text: text,
                platform,
                postId: tweetResp.data.id,
            },
        });
        return res.status(200).send({ success: true, data: tweetResp.data });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.shareImgWithTweet = shareImgWithTweet;
