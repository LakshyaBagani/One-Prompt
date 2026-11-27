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
  origin: (origin, callback) => {
    // Allow ALL origins - this function dynamically accepts any origin
    // This is the ONLY way to allow all origins while using credentials: true
    callback(null, true);
  },
  credentials: true, // Required for cookies/JWT tokens
  methods: ["GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"],
  allowedHeaders: ["Content-Type", "Authorization", "X-Requested-With"],
  exposedHeaders: ["Set-Cookie"],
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
