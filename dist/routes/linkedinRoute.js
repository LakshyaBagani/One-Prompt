"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const linkdinController_1 = require("../controller/linkdinController");
const protectRoute_1 = __importDefault(require("../middleware/protectRoute"));
const multer_1 = __importDefault(require("multer"));
const usersShare_1 = require("../controller/usersShare");
const upload = (0, multer_1.default)({ storage: multer_1.default.memoryStorage() });
const router = express_1.default.Router();
router.get('/linkedin/login', linkdinController_1.userLogin);
router.get('/linkedin/token', protectRoute_1.default, linkdinController_1.getUsersAccess);
router.post('/linkedin/info', protectRoute_1.default, linkdinController_1.getUserUrn);
router.post('/linkedin/textShare', protectRoute_1.default, linkdinController_1.shareTextOnly);
router.post('/linkedin/imgVedioShare', protectRoute_1.default, upload.single("file"), linkdinController_1.imageAndTextShare);
router.get('/linkedin/allPosts', protectRoute_1.default, usersShare_1.getAllUserShare);
exports.default = router;
