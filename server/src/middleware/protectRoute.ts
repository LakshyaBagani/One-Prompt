import { Request, Response, NextFunction } from "express";
import jwt from "jsonwebtoken";

interface AuthRequest extends Request {
  userId?: number;
}


const authProtect = async (req: AuthRequest, res: Response, next: NextFunction) => {
  try {
   
    let token = req.cookies?.jwt;
    
    if (!token && req.headers.authorization) {
      const authHeader = req.headers.authorization;
      if (authHeader.startsWith('Bearer ')) {
        token = authHeader.substring(7);
      }
    }
  
    if (!process.env.MY_SERCET_KEY) {
      throw new Error("JWT secret key undefined");
    }

    if (!token) {
      console.log("Token not found - checking cookies and headers");
      return res.status(401).send({ success: false, message: "No token provided" });
    }

    const decode = jwt.verify(token, process.env.MY_SERCET_KEY) as { userId: number };
    req.userId = decode.userId;

    next();
  } catch (error) {
    console.error("Token verification error:", error);
    res.status(401).send({ success: false, message: "Invalid or expired token" });
  }
};

export default authProtect;
export type { AuthRequest };