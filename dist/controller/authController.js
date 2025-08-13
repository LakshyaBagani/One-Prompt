"use strict";
var __awaiter = (this && this.__awaiter) || function (thisArg, _arguments, P, generator) {
    function adopt(value) { return value instanceof P ? value : new P(function (resolve) { resolve(value); }); }
    return new (P || (P = Promise))(function (resolve, reject) {
        function fulfilled(value) { try { step(generator.next(value)); } catch (e) { reject(e); } }
        function rejected(value) { try { step(generator["throw"](value)); } catch (e) { reject(e); } }
        function step(result) { result.done ? resolve(result.value) : adopt(result.value).then(fulfilled, rejected); }
        step((generator = generator.apply(thisArg, _arguments || [])).next());
    });
};
var __importDefault = (this && this.__importDefault) || function (mod) {
    return (mod && mod.__esModule) ? mod : { "default": mod };
};
Object.defineProperty(exports, "__esModule", { value: true });
exports.Signup = void 0;
const nodemailer_1 = __importDefault(require("../config/nodemailer"));
const Signup = (req, res) => __awaiter(void 0, void 0, void 0, function* () {
    // const verificationCode = Math.floor(100000 + Math.random()*900000).toString();
    // try {
    //     const {name , email , password} = req.body;
    //     if(!name || !email || !password){
    //         return res.status(400).send({success:true , message:error})
    //     }
    // } catch (error) {
    //     return res.status(500).send({success:false , message:error})
    // }
    const { email } = req.body;
    const mailOption = {
        from: process.env.SENDER_EMAIL,
        to: email,
        subject: "Verify",
        text: "Send checking mail options"
    };
    console.log(process.env.SMPT_USER);
    yield nodemailer_1.default.sendMail(mailOption);
    res.send({ success: true, messgae: "Mail has been send" });
});
exports.Signup = Signup;
