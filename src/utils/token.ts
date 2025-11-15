import jwt from 'jsonwebtoken'
import { Response } from 'express'

const generateToken = async (UserId:number,res:Response) : Promise<string> =>{

    if(!process.env.MY_SERCET_KEY){
        console.error("JWT key is not define in enviornment variables")
        throw new Error("JWT secret key undefined")
    }

    const token = jwt.sign({ userId: UserId } , process.env.MY_SERCET_KEY , {expiresIn:'15d'})
    
    // Determine sameSite and secure based on environment
    const isProduction = process.env.NODE_ENV === 'production';
    const sameSite = isProduction ? 'none' : 'lax';
    const secure = isProduction;
    
    res.cookie("jwt", token, {
        maxAge: 15 * 24 * 60 * 60 * 1000, // 15 days
        httpOnly: true,
        sameSite: sameSite as 'lax' | 'none' | 'strict',
        secure: secure,
        path: '/', // Ensure cookie is available for all paths
    })
    
    console.log("Token generated and cookie set:", {
        token: token.substring(0, 20) + "...",
        sameSite,
        secure,
        httpOnly: true
    });
    return token;
}

export default generateToken