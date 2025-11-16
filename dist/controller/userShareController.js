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
exports.updatePostCount = exports.getAllUserShare = void 0;
const db_1 = __importDefault(require("../config/db"));
const getAllUserShare = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const userId = req.userId;
        if (!userId) {
            return res
                .status(404)
                .send({ success: false, message: "Unauthorised access" });
        }
        const usershare = yield db_1.default.userShare.findMany({
            where: { userId },
            orderBy: { createdAt: "desc" },
        });
        if (usershare.length === 0) {
            return res.status(200).send({ success: true, userShare: [], message: "No user share found" });
        }
        return res
            .status(200)
            .send({
            success: true,
            userShare: usershare,
            message: "User share response fetched successfully.",
        });
    }
    catch (error) {
        res.status(500).send({ success: false, message: error });
    }
});
exports.getAllUserShare = getAllUserShare;
const updatePostCount = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    try {
        const userId = req.userId;
        if (!userId) {
            return res.status(400).json({ error: "User ID is required" });
        }
        const user = yield db_1.default.user.findUnique({
            where: { id: userId },
        });
        if (!user) {
            return res.status(400).json({ error: "User not found" });
        }
        yield db_1.default.user.update({
            where: { id: userId },
            data: { FreeCount: user.FreeCount + 1 },
        });
        return res.status(200).json({ message: "Post count updated successfully" });
    }
    catch (error) {
        res.status(500).send({ success: false, message: error });
    }
});
exports.updatePostCount = updatePostCount;
