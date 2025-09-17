import { Request, Response } from "express";
import prisma from "../config/db";

export const getAllUserShare = async (req: Request, res: Response) => {
  try {
    const { userId } = req.body;

    if (!userId) {
      return res
        .status(404)
        .send({ success: false, message: "Unauthorised access" });
    }

    const usershare = await prisma.userShare.findMany({
      where: { userId },
      orderBy: { createdAt: "desc" },
    });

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
