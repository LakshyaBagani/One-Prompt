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
exports.invalidateExpiredTokens = exports.linkedinLoginStatus = exports.imageAndTextShare = exports.shareTextOnly = exports.getUserUrn = exports.getUsersAccess = exports.userLogin = void 0;
const axios_1 = __importDefault(require("axios"));
const db_1 = __importDefault(require("../config/db"));
const https_1 = __importDefault(require("https"));
const userLogin = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const state = Math.random().toString(36).substring(2);
        const REDIRECT_URI = process.env.LINKEDIN_REDIRECT_URI;
        const CLIENT_ID = process.env.CLIENT_ID;
        console.log("Redirect URI", REDIRECT_URI);
        console.log("Client ID", CLIENT_ID);
        const scopes = [
            "openid",
            "profile",
            "email",
            "w_member_social"
        ];
        const authURL = `https://www.linkedin.com/oauth/v2/authorization?response_type=code&client_id=${CLIENT_ID}&redirect_uri=${encodeURIComponent(REDIRECT_URI)}&scope=${encodeURIComponent(scopes.join(" "))}&state=${state}`;
        console.log("Auth URL", authURL);
        res.redirect(authURL);
    }
    catch (error) {
        console.error("LinkedIn Auth Error:", error);
        res.status(500).send({ success: false, message: "LinkedIn Auth Failed" });
    }
});
exports.userLogin = userLogin;
const getUsersAccess = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const code = req.query.code;
        const userId = req.userId;
        const httpsAgent = new https_1.default.Agent({ family: 4 });
        if (!userId) {
            console.log("User not found");
            return res
                .status(404)
                .send({ success: false, message: "User not found" });
        }
        if (!code || typeof code !== "string") {
            console.log("Missing authorization code");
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
                    expiresAt: new Date(Date.now() + 60 * 24 * 60 * 60 * 1000),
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
        const { accessToken } = req.body;
        const userId = req.userId;
        if (!accessToken) {
            return res.status(400).json({ error: "Missing access token" });
        }
        if (!userId) {
            console.log("Missing userrID");
            return res.status(400).json({ error: "Missing user credientials" });
        }
        const existingUser = yield db_1.default.linkedinData.findUnique({
            where: { userId: userId },
        });
        if (existingUser) {
            return res.status(200).send({ success: true, existingUser });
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
        const { text } = req.body;
        const userId = req.userId;
        if (!userId) {
            console.log("Missing userrID");
            return res.status(400).json({ error: "Missing user credientials" });
        }
        const user = yield db_1.default.user.findUnique({
            where: { id: userId },
        });
        if (!user) {
            return res.status(400).json({ error: "User not found" });
        }
        if (user.Subscription === "FREE" && (user === null || user === void 0 ? void 0 : user.FreeCount) > 3) {
            return res.status(400).json({ error: "Free post limit reached" });
        }
        if (user.Subscription === "PROFESSIONAL" && (user === null || user === void 0 ? void 0 : user.FreeCount) > 30) {
            return res.status(400).json({ error: "Premium post limit reached" });
        }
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
        // Check if token is valid and not expired
        if (!userAccessToken.valid) {
            return res
                .status(401)
                .send({ success: false, message: "LinkedIn access token is invalid. Please reconnect your account." });
        }
        if (new Date() >= userAccessToken.expiresAt) {
            // Auto-invalidate expired token
            yield db_1.default.linkedinAccessToken.update({
                where: { userId: userId },
                data: { valid: false },
            });
            return res
                .status(401)
                .send({ success: false, message: "LinkedIn access token has expired. Please reconnect your account." });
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
                postId: response.data.id,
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
        const { caption } = req.body;
        const userId = req.userId;
        const platform = "Linkedin";
        if (!userId) {
            return res.status(401).json({ message: "Unauthorized access" });
        }
        const users = yield db_1.default.user.findUnique({
            where: { id: userId },
        });
        if (!users) {
            return res.status(400).json({ error: "User not found" });
        }
        if (users.Subscription === "FREE" && (users === null || users === void 0 ? void 0 : users.FreeCount) > 3) {
            return res.status(400).json({ error: "Free post limit reached" });
        }
        if (users.Subscription === "PROFESSIONAL" && (users === null || users === void 0 ? void 0 : users.FreeCount) > 30) {
            return res.status(400).json({ error: "Premium post limit reached" });
        }
        // Handle multiple files
        const files = req.files;
        if (!files || files.length === 0) {
            return res.status(400).send({ success: false, message: "No files found" });
        }
        // Validate file count
        if (files.length > 10) {
            return res.status(400).send({ success: false, message: "Maximum 10 files allowed" });
        }
        // Validate video-specific requirements
        const videos = files.filter(file => file.mimetype.startsWith('video/'));
        if (videos.length > 0) {
            // LinkedIn has specific video requirements
            for (const video of videos) {
                if (video.size > 5 * 1024 * 1024 * 1024) { // 5GB limit for videos
                    return res.status(400).send({
                        success: false,
                        message: `Video ${video.originalname} exceeds 5GB limit`
                    });
                }
            }
        }
        const LINKEDIN_API = "https://api.linkedin.com/v2";
        const user = yield db_1.default.linkedinData.findUnique({ where: { userId } });
        const token = yield db_1.default.linkedinAccessToken.findUnique({
            where: { userId },
        });
        if (!user || !token) {
            return res.status(404).send({ success: false, message: "No LinkedIn record found" });
        }
        // Check if token is valid and not expired
        if (!token.valid) {
            return res
                .status(401)
                .send({ success: false, message: "LinkedIn access token is invalid. Please reconnect your account." });
        }
        if (new Date() >= token.expiresAt) {
            // Auto-invalidate expired token
            yield db_1.default.linkedinAccessToken.update({
                where: { userId },
                data: { valid: false },
            });
            return res
                .status(401)
                .send({ success: false, message: "LinkedIn access token has expired. Please reconnect your account." });
        }
        const PERSON_URN = user.urn;
        const accessToken = token.accessToken;
        // Process multiple files
        const uploadedAssets = [];
        for (const file of files) {
            try {
                // Determine if file is image or video
                const isVideo = file.mimetype.startsWith('video/');
                const recipe = isVideo
                    ? "urn:li:digitalmediaRecipe:feedshare-video"
                    : "urn:li:digitalmediaRecipe:feedshare-image";
                // Register upload for each file
                const registerRes = yield axios_1.default.post(`${LINKEDIN_API}/assets?action=registerUpload`, {
                    registerUploadRequest: {
                        recipes: [recipe],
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
                console.log("Register response for file:", file.originalname, registerRes.data);
                const { uploadUrl } = registerRes.data.value.uploadMechanism["com.linkedin.digitalmedia.uploading.MediaUploadHttpRequest"];
                const asset = registerRes.data.value.asset;
                // Upload file to LinkedIn
                yield axios_1.default.post(uploadUrl, file.buffer, {
                    headers: {
                        Authorization: `Bearer ${accessToken}`,
                        "Content-Type": "application/octet-stream",
                    },
                });
                uploadedAssets.push({
                    status: "READY",
                    media: asset,
                    title: { text: file.originalname || "Uploaded via API" },
                });
                console.log(`Successfully uploaded: ${file.originalname} (${isVideo ? 'video' : 'image'})`);
            }
            catch (error) {
                console.error(`Failed to upload file ${file.originalname}:`, error);
                // Continue with other files even if one fails
            }
        }
        if (uploadedAssets.length === 0) {
            return res.status(500).send({
                success: false,
                message: "Failed to upload any files"
            });
        }
        // Determine media category based on uploaded content
        const hasVideos = files.some(file => file.mimetype.startsWith('video/'));
        const hasImages = files.some(file => file.mimetype.startsWith('image/'));
        let mediaCategory;
        if (hasVideos && hasImages) {
            mediaCategory = "MIXED_MEDIA";
        }
        else if (hasVideos) {
            mediaCategory = uploadedAssets.length > 1 ? "MULTIPLE_VIDEOS" : "VIDEO";
        }
        else {
            mediaCategory = uploadedAssets.length > 1 ? "MULTIPLE_IMAGES" : "IMAGE";
        }
        const postRes = yield axios_1.default.post(`${LINKEDIN_API}/ugcPosts`, {
            author: PERSON_URN,
            lifecycleState: "PUBLISHED",
            specificContent: {
                "com.linkedin.ugc.ShareContent": {
                    shareCommentary: {
                        text: caption,
                    },
                    shareMediaCategory: mediaCategory,
                    media: uploadedAssets,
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
                postId: postRes.data.id,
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
        const userId = req.userId;
        const userAccess = yield db_1.default.linkedinAccessToken.findUnique({
            where: { userId },
        });
        const status = true;
        if (!userAccess) {
            console.log("User not found");
            return res.status(404).send({ success: false, message: "User not found" });
        }
        if (userAccess.expiresAt && new Date(userAccess.expiresAt) < new Date()) {
            console.log("Token expired");
            return res.status(200).send({ success: true, status: false });
        }
        return res.status(200).send({ success: true, status: status });
    }
    catch (error) {
        res.status(500).send({ success: false, message: error });
    }
});
exports.linkedinLoginStatus = linkedinLoginStatus;
const invalidateExpiredTokens = () => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const result = yield db_1.default.linkedinAccessToken.updateMany({
            where: {
                expiresAt: { lt: new Date() },
                valid: true,
            },
            data: {
                valid: false,
            },
        });
        return result;
    }
    catch (error) {
        console.error("Error invalidating expired tokens:", error);
        throw error;
    }
});
exports.invalidateExpiredTokens = invalidateExpiredTokens;
