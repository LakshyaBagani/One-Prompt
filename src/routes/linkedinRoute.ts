import express from "express"
import { getUsersAccess , getUserUrn , imageAndTextShare, linkedinLoginStatus, shareTextOnly, userLogin } from "../controller/linkdinController";
import authProtect from "../middleware/protectRoute";
import multer from "multer"
import { getAllUserShare } from "../controller/usersShare";

const upload = multer({ storage: multer.memoryStorage() });
const router = express.Router();

router.get('/linkedin/login'  , userLogin);
router.get('/linkedin/token' , authProtect , getUsersAccess);
router.post('/linkedin/info'  , authProtect , getUserUrn);
router.post('/linkedin/textShare' , authProtect , shareTextOnly);
router.post('/linkedin/imgVedioShare' , authProtect , upload.single("file") , imageAndTextShare);
router.get('/linkedin/allPosts' , authProtect , getAllUserShare);
router.post('/linkedin/status' , authProtect , linkedinLoginStatus)

export default router;