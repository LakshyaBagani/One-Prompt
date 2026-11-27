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
const jsonwebtoken_1 = __importDefault(require("jsonwebtoken"));
const generateToken = (UserId, res) => __awaiter(void 0, void 0, void 0, function* () {
    if (!process.env.MY_SERCET_KEY) {
        console.error("JWT key is not define in enviornment variables");
        throw new Error("JWT secret key undefined");
    }
    const token = jsonwebtoken_1.default.sign({ userId: UserId }, process.env.MY_SERCET_KEY, { expiresIn: '15d' });
    // Determine sameSite and secure based on environment
    const isProduction = process.env.NODE_ENV === 'production';
    const sameSite = isProduction ? 'none' : 'lax';
    const secure = isProduction;
    res.cookie("jwt", token, {
        maxAge: 15 * 24 * 60 * 60 * 1000, // 15 days
        httpOnly: true,
        sameSite: sameSite,
        secure: secure,
        path: '/', // Ensure cookie is available for all paths
    });
    console.log("Token generated and cookie set:", {
        token: token.substring(0, 20) + "...",
        sameSite,
        secure,
        httpOnly: true
    });
    return token;
});
exports.default = generateToken;
