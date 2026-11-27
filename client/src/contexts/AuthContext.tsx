import { createContext, useContext, useEffect, useState } from 'react';
import api from '@/lib/api';
import { getResponseMessage, getErrorMessage } from '@/lib/apiMessages';

interface User {
  id: string;
  email: string;
  name?: string;
}

interface AuthContextType {
  user: User | null;
  loading: boolean;
  signOut: () => Promise<string>;
  setUser: (user: User | null) => void;
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    // Check if user is already logged in (has token)
    const checkAuthStatus = () => {
      const token = localStorage.getItem('authToken');
      const userData = localStorage.getItem('userData');
      const tokenCreatedAt = localStorage.getItem('authToken_created_at');
      
      if (token && userData) {
        // Check if token has expired (5 days = 5 * 24 * 60 * 60 * 1000 ms)
        const FIVE_DAYS_IN_MS = 5 * 24 * 60 * 60 * 1000;
        
        if (tokenCreatedAt) {
          const createdTime = parseInt(tokenCreatedAt, 10);
          const currentTime = Date.now();
          const tokenAge = currentTime - createdTime;
          
          if (tokenAge > FIVE_DAYS_IN_MS) {
            // Token expired - clear everything
            localStorage.removeItem('authToken');
            localStorage.removeItem('userData');
            localStorage.removeItem('authToken_created_at');
            setUser(null);
            setLoading(false);
            return;
          }
        }
        
        try {
          const parsedUser = JSON.parse(userData);
          setUser(parsedUser);
        } catch (error) {
          console.error('Error parsing user data:', error);
          localStorage.removeItem('authToken');
          localStorage.removeItem('userData');
          localStorage.removeItem('authToken_created_at');
        }
      }
      setLoading(false);
    };

    checkAuthStatus();
  }, []);

  const signOut = async () => {
    let successMessage = 'You have been logged out of your account.';
    try {
      // Make POST request to your backend API for logout
      const token = localStorage.getItem('authToken');
      if (token) {
        const response = await api.post('/auth/logout', {}, {
          headers: {
            Authorization: `Bearer ${token}`
          }
        });
        successMessage = getResponseMessage(
          response,
          successMessage
        );
      }
    } catch (error) {
      console.error('Logout error:', error);
      const errorMessage = getErrorMessage(
        error,
        'Failed to sign out. Please try again.'
      );
      throw new Error(errorMessage);
    } finally {
      // Clear local storage regardless of backend response
      localStorage.removeItem('authToken');
      localStorage.removeItem('userData');
      localStorage.removeItem('authToken_created_at');
      setUser(null);
    }

    return successMessage;
  };

  const value = {
    user,
    loading,
    signOut,
    setUser,
  };

  return (
    <AuthContext.Provider value={value}>
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth() {
  const context = useContext(AuthContext);
  if (context === undefined) {
    throw new Error('useAuth must be used within an AuthProvider');
  }
  return context;
}
