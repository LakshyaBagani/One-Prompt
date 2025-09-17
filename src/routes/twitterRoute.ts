import express from "express";
import { redirectToXAuth } from "../controller/twitterController";
import { generateTokenFromRefreshToken } from "../controller/twitterController";
import { shareTweet } from "../controller/twitterController";
import { shareImgWithTweet } from "../controller/twitterController";
import { generateAccessToken } from "../controller/twitterController";
import authProtect from "../middleware/protectRoute";
import multer from "multer";

const upload = multer({ 
  storage: multer.memoryStorage(),
  limits: {
    fileSize: 100 * 1024 * 1024, 
    files: 4 
  },
});
const router = express.Router();

router.get('/twitter/login' , redirectToXAuth);
router.post('/twitter/token' ,  authProtect , generateAccessToken);
router.post('/twitter/shareTweet' ,  authProtect , shareTweet);
router.post('/twitter/shareImgWithTweet' ,  authProtect , upload.array("files", 10) , shareImgWithTweet);

export default router;