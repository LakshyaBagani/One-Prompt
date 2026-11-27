# OnePrompt Frontend

## Getting Started

Prerequisites:
- Node.js and npm (recommend managing via nvm)

Install and run locally:
```sh
npm install
npm run dev
```

## Tech Stack
- Vite
- TypeScript
- React
- shadcn-ui
- Tailwind CSS
- OpenRouter AI Integration (Claude 3.5 Sonnet)

## AI-Powered Content Generation

This application integrates with OpenRouter AI to automatically generate platform-specific social media content. The AI system:

- Analyzes your content ideas and generates platform-optimized posts
- Adapts content style for LinkedIn (business/formal), Twitter/X (sharp/compact), and Reddit (conversational)
- Includes appropriate hashtags, keywords, and engagement prompts
- Respects platform-specific character limits
- Provides real-time content previews for each platform

### How to Use AI Generation

1. Navigate to the "Create New Post" section
2. Enter your content idea or topic in the prompt field
3. Select the social media platforms you want to target
4. Click "Generate Drafts" to create AI-powered content
5. Review and edit the generated content as needed
6. Schedule or post immediately to your selected platforms

### Configuration

The application requires an OpenRouter API key for AI content generation. Follow these steps to configure it:

1. **Copy the environment template:**
   ```bash
   cp .env.example .env
   ```

2. **Get your OpenRouter API key:**
   - Visit [OpenRouter.ai](https://openrouter.ai)
   - Sign up for an account
   - Generate an API key from your account dashboard

3. **Configure your environment:**
   - Open the `.env` file
   - Replace `your_openrouter_api_key_here` with your actual API key:
     ```
     VITE_OPENROUTER_API_KEY=sk-or-v1-your-actual-api-key-here
     ```

4. **Restart your development server** after making changes to the `.env` file.

**Security Note**: Never commit your `.env` file to version control. The `.env.example` file is provided as a template.

## Development
- Use your preferred IDE to edit files in `src/`.
- Commit and push changes to your repository as usual.

## Deployment
Use any static hosting for Vite-built apps (e.g., Vercel, Netlify, Cloudflare Pages). Build with:
```sh
npm run build
```
Then deploy the `dist/` directory.
