"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const twitterController_1 = require("../controller/twitterController");
const router = express_1.default.Router();
router.get('/twitter/login', twitterController_1.redirectToXAuth);
exports.default = router;
