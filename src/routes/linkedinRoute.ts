import express from "express"
import { getUsersAccess , getUserUrn , imageAndTextShare, linkedinLoginStatus, shareTextOnly, userLogin } from "../controller/linkdinController";
import authProtect from "../middleware/protectRoute";
import multer from "multer"
import { getAllUserShare  , updatePostCount} from "../controller/userShareController";

const upload = multer({ 
  storage: multer.memoryStorage(),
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
    } else {
      cb(new Error('Only images (JPEG, PNG, GIF, WebP) and videos (MP4, AVI, MOV, WMV, FLV, WebM) are allowed'));
    }
  }
});
const router = express.Router();

router.get('/linkedin/login'  , userLogin);
router.get('/linkedin/token' , authProtect , getUsersAccess);
router.post('/linkedin/info'  , authProtect , getUserUrn);
router.post('/linkedin/textShare' , authProtect , shareTextOnly);
router.post('/linkedin/imgVideoShare' , authProtect , upload.array("files", 10) , imageAndTextShare);
router.get('/general/allPosts' , authProtect , getAllUserShare);
router.post('/general/updatePostCount' , authProtect , updatePostCount);
router.get('/linkedin/status' , authProtect , linkedinLoginStatus)

export default router;