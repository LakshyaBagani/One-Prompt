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
  origin: "h*",
  credentials: true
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
