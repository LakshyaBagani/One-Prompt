import { Request, Response } from "express";
import prisma from "../config/db";
import { AuthRequest } from "../middleware/protectRoute";

export const getAllUserShare = async (req: AuthRequest, res: Response) => {
  try {
    const userId  = req.userId;

    if (!userId) {
      return res
        .status(404)
        .send({ success: false, message: "Unauthorised access" });
    }

    const usershare = await prisma.userShare.findMany({
      where: { userId },
      orderBy: { createdAt: "desc" },
    });


    if(usershare.length === 0) {
      return res.status(200).send({ success: true, userShare: [], message: "No user share found" });
    }


    return res
      .status(200)
      .send({
        success: true,
        userShare: usershare,
        message: "User share response fetched successfully.",
      });
  } catch (error) {
    res.status(500).send({ success: false, message: error });
  }
};

export const updatePostCount = async (req:AuthRequest , res:Response)=>{
  try {
    const userId  = req.userId;

    if (!userId) {
      return res.status(400).json({ error: "User ID is required" });
    }

    const user = await prisma.user.findUnique({
      where: { id: userId },
    });

    if (!user) {
      return res.status(400).json({ error: "User not found" });
    }

    await prisma.user.update({
      where: { id: userId },
      data: { FreeCount: user.FreeCount + 1 },
    });

    return res.status(200).json({ message: "Post count updated successfully" });
  }
  catch (error) {
    res.status(500).send({ success: false, message: error });
  }
}