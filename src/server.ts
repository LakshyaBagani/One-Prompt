import express from 'express';
import dotenv from 'dotenv';
import cookieParser from 'cookie-parser';
import authRoute from "./routes/authRoute";
import linkedinRoute from "./routes/linkedinRoute";
import XRoute from "./routes/twitterRoute";
import cors from "cors";
import { tokenCronJob } from './utils/CronJob';

dotenv.config();

const app = express();

app.use(cors({
  origin: [
    "https://one-prompt-forntend.netlify.app",
    "http://localhost:8080"
  ], // Multiple allowed origins
  credentials: true,
  methods: ["GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"],
  allowedHeaders: ["Content-Type", "Authorization"],
}));


app.use(cookieParser());
app.use(express.json());
tokenCronJob();

app.use('/auth', authRoute);
app.use('/access' , linkedinRoute)
app.use('/access' , XRoute)

app.listen(3000, () => {
  console.log("Listening on the port 3000");
});
