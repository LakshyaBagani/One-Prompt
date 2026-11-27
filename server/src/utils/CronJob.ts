import cron from "node-cron";
import { invalidateExpiredTokens } from "../controller/linkdinController";

export const tokenCronJob = () => {
    cron.schedule("0 0 * * *", async () => {
      try {
        console.log("⏰ Running daily token validation...");
        await invalidateExpiredTokens();
      } catch (error) {
        console.error("❌ Cron job failed to invalidate expired tokens:", error);
      }
    }, {
      timezone: "UTC"
    });
  }