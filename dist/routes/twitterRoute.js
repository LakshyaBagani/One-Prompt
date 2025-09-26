"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const twitterController_1 = require("../controller/twitterController");
const twitterController_2 = require("../controller/twitterController");
const twitterController_3 = require("../controller/twitterController");
const twitterController_4 = require("../controller/twitterController");
const protectRoute_1 = __importDefault(require("../middleware/protectRoute"));
const multer_1 = __importDefault(require("multer"));
const upload = (0, multer_1.default)({
    storage: multer_1.default.memoryStorage(),
    limits: {
        fileSize: 100 * 1024 * 1024,
        files: 4
    },
});
const router = express_1.default.Router();
router.get('/twitter/login', twitterController_1.redirectToXAuth);
router.post('/twitter/token', protectRoute_1.default, twitterController_4.generateAccessToken);
router.post('/twitter/shareTweet', protectRoute_1.default, twitterController_2.shareTweet);
router.post('/twitter/shareImgWithTweet', protectRoute_1.default, upload.array("files", 10), twitterController_3.shareImgWithTweet);
exports.default = router;
