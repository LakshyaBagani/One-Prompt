"use strict";
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
const express_1 = __importDefault(require("express"));
const dotenv_1 = __importDefault(require("dotenv"));
const cookie_parser_1 = __importDefault(require("cookie-parser"));
const authRoute_1 = __importDefault(require("./routes/authRoute"));
const linkedinRoute_1 = __importDefault(require("./routes/linkedinRoute"));
const twitterRoute_1 = __importDefault(require("./routes/twitterRoute"));
const cors_1 = __importDefault(require("cors"));
const CronJob_1 = require("./utils/CronJob");
dotenv_1.default.config();
const app = (0, express_1.default)();
app.use((0, cors_1.default)({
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
app.use((0, cookie_parser_1.default)());
app.use(express_1.default.json());
(0, CronJob_1.tokenCronJob)();
app.use('/auth', authRoute_1.default);
app.use('/access', linkedinRoute_1.default);
app.use('/access', twitterRoute_1.default);
app.listen(3000, () => {
    console.log("Listening on the port 3000");
});
