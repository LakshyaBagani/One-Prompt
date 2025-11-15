import { Request, Response, NextFunction } from "express";
import jwt from "jsonwebtoken";

interface AuthRequest extends Request {
  userId?: number;
}


const authProtect = async (req: AuthRequest, res: Response, next: NextFunction) => {
  try {
    // Try to get token from cookies first, then from Authorization header as fallback
    let token = req.cookies?.jwt;
    
    // Fallback: Check Authorization header if cookie is not available
    if (!token && req.headers.authorization) {
      const authHeader = req.headers.authorization;
      if (authHeader.startsWith('Bearer ')) {
        token = authHeader.substring(7);
      }
    }
    
    console.log("Token check:", {
      hasCookie: !!req.cookies?.jwt,
      hasAuthHeader: !!req.headers.authorization,
      tokenFound: !!token,
      cookies: req.cookies
    });
  
    if (!process.env.MY_SERCET_KEY) {
      throw new Error("JWT secret key undefined");
    }

    if (!token) {
      console.log("Token not found - checking cookies and headers");
      return res.status(401).send({ success: false, message: "No token provided" });
    }

    const decode = jwt.verify(token, process.env.MY_SERCET_KEY) as { userId: number };
    req.userId = decode.userId;
    console.log("Token verified successfully for userId:", decode.userId);

    next();
  } catch (error) {
    console.error("Token verification error:", error);
    res.status(401).send({ success: false, message: "Invalid or expired token" });
  }
};

export default authProtect;
export type { AuthRequest };