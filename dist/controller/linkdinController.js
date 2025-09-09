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
exports.linkedinLoginStatus = exports.imageAndTextShare = exports.shareTextOnly = exports.getUserUrn = exports.getUsersAccess = exports.userLogin = void 0;
const axios_1 = __importDefault(require("axios"));
const db_1 = __importDefault(require("../config/db"));
const https_1 = __importDefault(require("https"));
const userLogin = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const state = Math.random().toString(36).substring(2);
        const REDIRECT_URI = process.env.LINKEDIN_REDIRECT_URI;
        const CLIENT_ID = process.env.CLIENT_ID;
        const authURL = `https://www.linkedin.com/oauth/v2/authorization?response_type=code&client_id=${CLIENT_ID}&redirect_uri=${encodeURIComponent(REDIRECT_URI)}&scope=openid%20profile%20email%20w_member_social&state=${state}`;
        res.redirect(authURL);
    }
    catch (error) {
        res.status(500).send({ success: false, message: error });
    }
});
exports.userLogin = userLogin;
const getUsersAccess = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const code = req.query.code;
        const userId = req.userId;
        const httpsAgent = new https_1.default.Agent({ family: 4 });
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
        const tokenResponse = yield axios_1.default.post("https://www.linkedin.com/oauth/v2/accessToken", new URLSearchParams({
            grant_type: "authorization_code",
            code: code,
            redirect_uri: process.env.LINKEDIN_REDIRECT_URI,
            client_id: process.env.CLIENT_ID,
            client_secret: process.env.CLIENT_SECRET,
        }).toString(), {
            headers: { "Content-Type": "application/x-www-form-urlencoded" },
            httpsAgent,
        });
        console.log("Response", tokenResponse.data);
        const newAccessToken = tokenResponse.data.access_token;
        const user = yield db_1.default.linkedinAccessToken.findFirst({
            where: { userId },
        });
        if (user) {
            yield db_1.default.linkedinAccessToken.update({
                where: {
                    userId: userId,
                },
                data: {
                    accessToken: newAccessToken,
                },
            });
            console.log("User exists");
        }
        else {
            yield db_1.default.linkedinAccessToken.create({
                data: {
                    userId: userId,
                    accessToken: newAccessToken,
                    expiresAt: new Date(Date.now() + 60 * 24 * 60 * 60 * 1000),
                },
            });
            console.log("User not exists");
        }
        return res
            .status(200)
            .send({ success: true, response: tokenResponse.data });
    }
    catch (error) {
        console.log(error);
        return res.status(500).send({ success: false, message: error });
    }
});
exports.getUsersAccess = getUsersAccess;
const getUserUrn = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { accessToken, userId } = req.body;
        if (!accessToken) {
            return res.status(400).json({ error: "Missing access token" });
        }
        const httpsAgent = new https_1.default.Agent({ family: 4 });
        const response = yield axios_1.default.get("https://api.linkedin.com/v2/userinfo", {
            httpsAgent,
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/json",
                "X-Restli-Protocol-Version": "2.0.0",
            },
            timeout: 30000,
        });
        const userSub = response.data.sub;
        const authorUrn = `urn:li:person:${userSub}`;
        const existingUser = yield db_1.default.linkedinData.findUnique({
            where: { urn: authorUrn },
        });
        if (existingUser) {
            return res.status(200).send({ success: true, existingUser });
        }
        const linkedinData = yield db_1.default.linkedinData.create({
            data: {
                urn: authorUrn,
                email: response.data.email,
                picture: response.data.picture,
                name: response.data.name,
                userId: userId,
            },
        });
        return res.status(200).send({ success: true, linkedinData });
    }
    catch (error) {
        console.log(error);
        return res
            .status(500)
            .send({ success: false, message: error, msg: "Not found" });
    }
});
exports.getUserUrn = getUserUrn;
const shareTextOnly = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { text, userId } = req.body;
        const platform = "Linkedin";
        if (!(text === null || text === void 0 ? void 0 : text.trim())) {
            return res
                .status(400)
                .send({ success: false, message: "Post text cannot be empty" });
        }
        const userAccessToken = yield db_1.default.linkedinAccessToken.findUnique({
            where: { userId: userId },
        });
        const linkedinInfo = yield db_1.default.linkedinData.findUnique({
            where: { userId: userId },
        });
        if (!userAccessToken || !linkedinInfo) {
            return res
                .status(404)
                .send({ success: false, message: "No LinkedIn record found" });
        }
        const personUrn = linkedinInfo.urn;
        const httpsAgent = new https_1.default.Agent({ family: 4 });
        const payload = {
            author: personUrn,
            lifecycleState: "PUBLISHED",
            specificContent: {
                "com.linkedin.ugc.ShareContent": {
                    shareCommentary: {
                        text,
                    },
                    shareMediaCategory: "NONE",
                },
            },
            visibility: {
                "com.linkedin.ugc.MemberNetworkVisibility": "PUBLIC",
            },
        };
        const response = yield axios_1.default.post("https://api.linkedin.com/v2/ugcPosts", payload, {
            httpsAgent,
            headers: {
                Authorization: `Bearer ${userAccessToken.accessToken}`,
                "X-Restli-Protocol-Version": "2.0.0",
                "Content-Type": "application/json",
            },
        });
        console.log(`Text share response ${response.data}`);
        const share = yield db_1.default.userShare.create({
            data: {
                userId: userId,
                text: text,
                platform,
            },
        });
        console.log("User share log", share);
        return res.status(200).send({ success: true, data: response.data });
    }
    catch (error) {
        console.error("LinkedIn share error:", error);
        return res.status(500).send({ success: false, message: error });
    }
});
exports.shareTextOnly = shareTextOnly;
const imageAndTextShare = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { userId, caption } = req.body;
        const platform = "Linkedin";
        if (!userId) {
            return res.status(401).json({ message: "Unauthorized access" });
        }
        if (!req.file) {
            return res.status(400).send({ success: false, message: "No file found" });
        }
        const LINKEDIN_API = "https://api.linkedin.com/v2";
        const user = yield db_1.default.linkedinData.findUnique({ where: { userId } });
        const token = yield db_1.default.linkedinAccessToken.findUnique({
            where: { userId },
        });
        const PERSON_URN = user === null || user === void 0 ? void 0 : user.urn;
        const accessToken = token === null || token === void 0 ? void 0 : token.accessToken;
        const registerRes = yield axios_1.default.post(`${LINKEDIN_API}/assets?action=registerUpload`, {
            registerUploadRequest: {
                recipes: ["urn:li:digitalmediaRecipe:feedshare-image"],
                owner: PERSON_URN,
                serviceRelationships: [
                    {
                        relationshipType: "OWNER",
                        identifier: "urn:li:userGeneratedContent",
                    },
                ],
            },
        }, {
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/json",
            },
        });
        console.log("Register response", registerRes.data);
        const { uploadUrl } = registerRes.data.value.uploadMechanism["com.linkedin.digitalmedia.uploading.MediaUploadHttpRequest"];
        const asset = registerRes.data.value.asset;
        yield axios_1.default.post(uploadUrl, req.file.buffer, {
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/octet-stream",
            },
        });
        const postRes = yield axios_1.default.post(`${LINKEDIN_API}/ugcPosts`, {
            author: PERSON_URN,
            lifecycleState: "PUBLISHED",
            specificContent: {
                "com.linkedin.ugc.ShareContent": {
                    shareCommentary: {
                        text: caption,
                    },
                    shareMediaCategory: "IMAGE",
                    media: [
                        {
                            status: "READY",
                            media: asset,
                            title: { text: "Uploaded via API" },
                        },
                    ],
                },
            },
            visibility: {
                "com.linkedin.ugc.MemberNetworkVisibility": "PUBLIC",
            },
        }, {
            headers: {
                Authorization: `Bearer ${accessToken}`,
                "Content-Type": "application/json",
            },
        });
        console.log("Post response", postRes.data);
        const share = yield db_1.default.userShare.create({
            data: {
                userId: userId,
                text: caption,
                platform,
            },
        });
        return res.status(200).send({
            success: true,
            message: "Post share successfully",
            post: postRes.data,
        });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.imageAndTextShare = imageAndTextShare;
const linkedinLoginStatus = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { userId } = req.body;
        const userAccess = yield db_1.default.linkedinAccessToken.findUnique({
            where: { userId },
        });
        const status = userAccess === null || userAccess === void 0 ? void 0 : userAccess.valid;
        return res.status(200).send({ success: true, status: status });
    }
    catch (error) {
        res.status(500).send({ success: false, message: error });
    }
});
exports.linkedinLoginStatus = linkedinLoginStatus;
