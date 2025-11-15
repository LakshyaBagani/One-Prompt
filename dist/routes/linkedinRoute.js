"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const linkdinController_1 = require("../controller/linkdinController");
const protectRoute_1 = __importDefault(require("../middleware/protectRoute"));
const multer_1 = __importDefault(require("multer"));
const userShareController_1 = require("../controller/userShareController");
const upload = (0, multer_1.default)({
    storage: multer_1.default.memoryStorage(),
    limits: {
        fileSize: 100 * 1024 * 1024,
        files: 10
    },
    fileFilter: (req, file, cb) => {
        const allowedImageTypes = ['image/jpeg', 'image/png', 'image/gif', 'image/webp'];
        const allowedVideoTypes = ['video/mp4', 'video/avi', 'video/mov', 'video/wmv', 'video/flv', 'video/webm'];
        const allowedTypes = [...allowedImageTypes, ...allowedVideoTypes];
        if (allowedTypes.includes(file.mimetype)) {
            cb(null, true);
        }
        else {
            cb(new Error('Only images (JPEG, PNG, GIF, WebP) and videos (MP4, AVI, MOV, WMV, FLV, WebM) are allowed'));
        }
    }
});
const router = express_1.default.Router();
router.get('/linkedin/login', linkdinController_1.userLogin);
router.get('/linkedin/token', protectRoute_1.default, linkdinController_1.getUsersAccess);
router.post('/linkedin/info', protectRoute_1.default, linkdinController_1.getUserUrn);
router.post('/linkedin/textShare', protectRoute_1.default, linkdinController_1.shareTextOnly);
router.post('/linkedin/imgVideoShare', protectRoute_1.default, upload.array("files", 10), linkdinController_1.imageAndTextShare);
router.get('/general/allPosts', protectRoute_1.default, userShareController_1.getAllUserShare);
router.post('/general/updatePostCount', protectRoute_1.default, userShareController_1.updatePostCount);
router.get('/linkedin/status', protectRoute_1.default, linkdinController_1.linkedinLoginStatus);
exports.default = router;
