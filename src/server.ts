import express from 'express';
import dotenv from 'dotenv';
import cookieParser from 'cookie-parser';
import authRoute from "./routes/authRoute";
import linkedinRoute from "./routes/linkedinRoute";
import cors from "cors";

dotenv.config();

const app = express();

app.use(cors({
  origin: (origin, callback) => {
    callback(null, origin || "*");
  },
  credentials: true
}));


app.use(cookieParser());
app.use(express.json());

app.use('/auth', authRoute);
app.use('/access' , linkedinRoute)

app.listen(3000, () => {
  console.log("Listening on the port 3000");
});
