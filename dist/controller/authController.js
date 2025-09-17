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
exports.resetPassword = exports.verifyOTP = exports.sendOTP = exports.Logout = exports.Login = exports.Signup = void 0;
const nodemailer_1 = __importDefault(require("../config/nodemailer"));
const db_1 = __importDefault(require("../config/db"));
const bcrypt_1 = __importDefault(require("bcrypt"));
const token_1 = __importDefault(require("../utils/token"));
const mailOption_1 = __importDefault(require("../utils/mailOption"));
const authZodSchema_1 = require("../model/authZodSchema");
const Signup = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const validationResult = authZodSchema_1.signupSchema.safeParse(req.body);
        if (!validationResult.success) {
            return res.status(400).send({
                success: false,
                message: "Validation failed",
            });
        }
        const { name, email, password } = validationResult.data;
        const existingUser = yield db_1.default.user.findUnique({
            where: { email },
        });
        if (existingUser) {
            return res
                .status(400)
                .send({ success: false, message: "User already exists" });
        }
        const salt = yield bcrypt_1.default.genSalt(10);
        const hashPassword = yield bcrypt_1.default.hash(password, salt);
        const newUser = yield db_1.default.user.create({
            data: {
                name,
                email,
                password: hashPassword,
            },
        });
        const token = yield (0, token_1.default)(newUser.id, res);
        return res.status(201).send({
            success: true,
            message: "User signup successfully",
            user: newUser,
            token,
        });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.Signup = Signup;
const Login = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const validationResult = authZodSchema_1.loginSchema.safeParse(req.body);
        if (!validationResult.success) {
            return res.status(400).send({
                success: false,
                message: "Validation failed",
            });
        }
        const { email, password } = validationResult.data;
        const user = yield db_1.default.user.findUnique({ where: { email } });
        if (!user) {
            return res
                .status(404)
                .send({ success: false, message: "User does not exists" });
        }
        const verifyPassword = yield bcrypt_1.default.compare(password, user.password);
        if (!verifyPassword) {
            return res
                .status(401)
                .send({ success: false, message: "Password does not match" });
        }
        const token = yield (0, token_1.default)(user.id, res);
        return res.status(200).send({
            success: true,
            message: "User logged in successfully",
            token,
            user: { email: user.email },
        });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.Login = Login;
const Logout = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        res.clearCookie("jwt");
        return res
            .status(200)
            .send({ success: true, message: "User log out successfully" });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.Logout = Logout;
const sendOTP = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { email } = req.body;
        if (!email) {
            return res
                .status(400)
                .send({ success: false, message: "Email is required" });
        }
        const verificationCode = Math.floor(100000 + Math.random() * 900000).toString();
        yield db_1.default.user.update({
            where: { email: email },
            data: { OTPCode: verificationCode },
        });
        const mailOptions = (0, mailOption_1.default)(email, verificationCode);
        yield nodemailer_1.default.sendMail(mailOptions);
        return res
            .status(200)
            .send({ success: true, message: "OTP send successfully!" });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.sendOTP = sendOTP;
const verifyOTP = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { verificationCode, email } = req.body;
        if (!verificationCode) {
            return res.status(400).send({ success: false, message: "OTP not received" });
        }
        const user = yield db_1.default.user.findUnique({ where: { email } });
        if (!user) {
            return res.status(400).send({ success: false, message: "User not found" });
        }
        const otp = user.OTPCode;
        if (verificationCode != otp) {
            return res.status(400).send({ success: false, message: "Invalid OTP" });
        }
        yield db_1.default.user.update({
            where: { email: email },
            data: { isVerified: true, OTPCode: "" },
        });
        return res.status(200).send({ success: true, message: "Email verified successfully" });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.verifyOTP = verifyOTP;
const resetPassword = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const { email, password, newPassword } = req.body;
        if (!password || !newPassword || !email) {
            return res.status(400).send({ success: false, message: "Invalid creditentials" });
        }
        if (password === newPassword) {
            return res.status(400).send({ success: false, message: "Password cannot be same" });
        }
        const user = yield db_1.default.user.findUnique({ where: { email } });
        if (!user) {
            return res.status(400).send({ success: false, message: "User not found" });
        }
        const verifyPassword = yield bcrypt_1.default.compare(password, user.password);
        if (!verifyPassword) {
            return res.status(401).send({ success: false, message: "Invalid credientials" });
        }
        const salt = yield bcrypt_1.default.genSalt(10);
        const hashPassword = yield bcrypt_1.default.hash(newPassword, salt);
        yield db_1.default.user.update({
            where: { email: email },
            data: { password: hashPassword },
        });
        return res
            .status(200)
            .send({ success: true, message: "Password reset successfully" });
    }
    catch (error) {
        return res.status(500).send({ success: false, message: error });
    }
});
exports.resetPassword = resetPassword;
