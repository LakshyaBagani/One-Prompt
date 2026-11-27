"use strict";
Object.defineProperty(exports, "__esModule", { value: true });
exports.redirectToXAuth = void 0;
const redirectToXAuth = (req, res) => {
    const client_id = process.env.X_CLIENT_ID;
    const redirect_uri = process.env.X_REDIRECT_URI;
    const scope = encodeURIComponent("tweet.read tweet.write users.read offline.access");
    const state = Math.random().toString(36).substring(2);
    const authUrl = `https://twitter.com/i/oauth2/authorize?response_type=code&client_id=${client_id}&redirect_uri=${redirect_uri}&scope=${scope}&state=${state}`;
    res.redirect(authUrl);
};
exports.redirectToXAuth = redirectToXAuth;
