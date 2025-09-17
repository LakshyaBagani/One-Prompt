"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const xController_1 = require("../controller/xController");
const router = express_1.default.Router();
router.get('/x/login', xController_1.redirectToXAuth);
exports.default = router;
