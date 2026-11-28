import axios from 'axios';

// Backend URL: set VITE_API_BASE_URL (see .env.example); defaults to a local server.
const BACKEND_URL = (import.meta.env.VITE_API_BASE_URL || 'http://localhost:3000').replace(/\/$/, '');

// Create axios instance with base configuration
const api = axios.create({
  baseURL: BACKEND_URL,
  timeout: 30000,
  headers: {
    'Content-Type': 'application/json',
    'Accept': 'application/json',
  },
});

// Export base URL for OAuth redirects and other use cases
export const getBaseURL = () => BACKEND_URL;

// Request interceptor to add auth token
api.interceptors.request.use(
  (config) => {
    const token = localStorage.getItem('authToken');
    if (token) {
      config.headers.Authorization = `Bearer ${token}`;
    }
    
    // If FormData is being sent, let axios set Content-Type automatically with boundary
    if (config.data instanceof FormData) {
      delete config.headers['Content-Type'];
    }
    
    return config;
  },
  (error) => {
    return Promise.reject(error);
  }
);

// Response interceptor for error handling
api.interceptors.response.use(
  (response) => {
    return response;
  },
  (error) => {
    console.error('API Error:', error);
    
    // Don't automatically logout on 401 errors
    // Users will only be logged out when they explicitly click the logout button
    // 401 errors are handled by individual components as needed
    
    // Enhance error object with more details
    if (error.code === 'ERR_NETWORK') {
      error.message = 'Network error. Please check your internet connection and ensure the server is running.';
    } else if (error.code === 'ECONNABORTED') {
      error.message = 'Request timeout. The server is taking too long to respond.';
    } else if (!error.response) {
      error.message = 'Server is not responding. Please check if the backend server is running.';
    }
    
    return Promise.reject(error);
  }
);

export default api;
