import { Request, Response } from "express";
import transporter from "../config/nodemailer";
import prisma from "../config/db";
import bcrypt from "bcrypt";
import generateToken from "../utils/token";
import mailOption from "../utils/mailOption";
import { signupSchema, loginSchema } from "../model/authZodSchema";

export const Signup = async (req: Request, res: Response) => {
  try {
    const validationResult = signupSchema.safeParse(req.body);
    
    if (!validationResult.success) {
      return res.status(400).send({
        success: false,
        message: "Validation failed",
      });
    }

    const { name, email, password } = validationResult.data;

    const existingUser = await prisma.user.findUnique({
      where: { email },
    });

    if (existingUser) {
      return res
        .status(400)
        .send({ success: false, message: "User already exists" });
    }

    const salt = await bcrypt.genSalt(10);
    const hashPassword = await bcrypt.hash(password, salt);

    const newUser = await prisma.user.create({
      data: {
        name,
        email,
        password: hashPassword,
      },
    });

    const token = await generateToken(newUser.id, res);

    return res.status(201).send({
      success: true,
      message: "User signup successfully",
      user: newUser,
      token,
    });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};

export const Login = async (req: Request, res: Response) => {
  try {
    const validationResult = loginSchema.safeParse(req.body);
    
    if (!validationResult.success) {
      return res.status(400).send({
        success: false,
        message: "Validation failed",
      });
    }

    const { email, password } = validationResult.data;
    const user = await prisma.user.findUnique({ where: { email } });

    if (!user) {
      return res
        .status(404)
        .send({ success: false, message: "User does not exists" });
    }

    const verifyPassword = await bcrypt.compare(password, user.password);

    if (!verifyPassword) {
      return res
        .status(401)
        .send({ success: false, message: "Password does not match" });
    }

    const token = await generateToken(user.id, res);

    return res.status(200).send({
      success: true,
      message: "User logged in successfully",
      token,
      user: { email: user.email },
    });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};

export const Logout = async (req: Request, res: Response) => {
  try {
    res.clearCookie("jwt");
    return res
      .status(200)
      .send({ success: true, message: "User log out successfully" });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};

export const sendOTP = async (req: Request, res: Response) => {
  try {
    const { email } = req.body;

    if (!email) {
      return res
        .status(400)
        .send({ success: false, message: "Email is required" });
    }

    const verificationCode = Math.floor(
      100000 + Math.random() * 900000
    ).toString();

    await prisma.user.update({
      where: { email: email },
      data: { OTPCode: verificationCode },
    });

    const mailOptions = mailOption(email , verificationCode)

    await transporter.sendMail(mailOptions);

    return res
      .status(200)
      .send({ success: true, message: "OTP send successfully!" });
  } catch (error) {
    return res.status(500).send({ success: false, message: error });
  }
};


export const verifyOTP = async(req:Request , res:Response)=>{
    try {
      const {verificationCode , email} = req.body

      if(!verificationCode){
        return res.status(400).send({success:false , message:"OTP not received"})
      }

      const user = await prisma.user.findUnique({where:{email}})

      if(!user){
        return res.status(400).send({success:false , message:"User not found"})
      }

      const otp = user.OTPCode

      if(verificationCode != otp){
        return res.status(400).send({success:false , message:"Invalid OTP"})
      }

      await prisma.user.update({
        where: { email: email },
        data: { isVerified : true , OTPCode:"" },
      })

      return res.status(200).send({success:true , message:"Email verified successfully"})

    } catch (error) {
      return res.status(500).send({ success: false, message: error });
    }
}


export const resetPassword = async(req:Request , res:Response)=>{
    try {
      
      const {email ,password , newPassword} = req.body;

      if(!password || !newPassword || !email){
        return res.status(400).send({success:false , message:"Invalid creditentials"})
      }

      if(password === newPassword){
        return res.status(400).send({success:false , message:"Password cannot be same"})
      }

      const user = await prisma.user.findUnique({where:{email}})

      if(!user){
        return res.status(400).send({success:false , message:"User not found"})
      }

      const verifyPassword = await bcrypt.compare(password , user.password)
      
      if(!verifyPassword){
        return res.status(401).send({success:false , message:"Invalid credientials"})
      }

      const salt = await bcrypt.genSalt(10);
      const hashPassword = await bcrypt.hash(newPassword, salt);

      await prisma.user.update({
        where: { email: email },
        data: { password : hashPassword },
      })

      return res
        .status(200)
        .send({ success: true, message: "Password reset successfully" });

    } catch (error) {
      return res.status(500).send({ success: false, message: error });
    }
}

