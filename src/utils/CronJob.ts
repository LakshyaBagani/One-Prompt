import cron from "node-cron";
import { invalidateExpiredTokens } from "../controller/linkdinController";

export const tokenCronJob = () => {
    cron.schedule("0 0 * * *", async () => {
      console.log("⏰ Running daily token validation...");
      await invalidateExpiredTokens();
    }, {
      timezone: "UTC"
    });
  }