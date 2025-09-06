import express from "express"
import { Signup , Login , Logout , sendOTP , verifyOTP , resetPassword  } from "../controller/authController";
const router = express.Router();

router.post('/signup' , Signup);
router.post('/login' , Login);
router.post('/logout' , Logout);
router.post('/otp' , sendOTP);
router.post('/verifyOTP' , verifyOTP);
router.post('/resetPassword' , resetPassword);

export default router