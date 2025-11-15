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
const authProtect = (req, res, next) => __awaiter(void 0, void 0, void 0, function* () {
    var _a, _b;
    try {
        // Try to get token from cookies first, then from Authorization header as fallback
        let token = (_a = req.cookies) === null || _a === void 0 ? void 0 : _a.jwt;
        // Fallback: Check Authorization header if cookie is not available
        if (!token && req.headers.authorization) {
            const authHeader = req.headers.authorization;
            if (authHeader.startsWith('Bearer ')) {
                token = authHeader.substring(7);
            }
        }
        console.log("Token check:", {
            hasCookie: !!((_b = req.cookies) === null || _b === void 0 ? void 0 : _b.jwt),
            hasAuthHeader: !!req.headers.authorization,
            tokenFound: !!token,
            cookies: req.cookies
        });
        if (!process.env.MY_SERCET_KEY) {
            throw new Error("JWT secret key undefined");
        }
        if (!token) {
            console.log("Token not found - checking cookies and headers");
            return res.status(401).send({ success: false, message: "No token provided" });
        }
        const decode = jsonwebtoken_1.default.verify(token, process.env.MY_SERCET_KEY);
        req.userId = decode.userId;
        console.log("Token verified successfully for userId:", decode.userId);
        next();
    }
    catch (error) {
        console.error("Token verification error:", error);
        res.status(401).send({ success: false, message: "Invalid or expired token" });
    }
});
exports.default = authProtect;
