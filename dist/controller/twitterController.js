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
exports.generateAccessToken = exports.redirectToXAuth = void 0;
const axios_1 = __importDefault(require("axios"));
const db_1 = __importDefault(require("../config/db"));
const redirectToXAuth = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    const client_id = process.env.X_CLIENT_ID;
    const redirect_uri = process.env.X_REDIRECT_URI;
    const scope = encodeURIComponent("tweet.read tweet.write users.read offline.access");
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
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.generateAccessToken = generateAccessToken;
