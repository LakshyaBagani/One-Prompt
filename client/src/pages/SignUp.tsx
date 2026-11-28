import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { InputOTP, InputOTPGroup, InputOTPSlot } from "@/components/ui/input-otp";
import { useToast } from "@/hooks/use-toast";
import { useAuth } from "@/contexts/AuthContext";
import api from "@/lib/api";
import { getResponseMessage, getErrorMessage } from "@/lib/apiMessages";
import { ArrowLeft, Mail, User, Lock, Shield } from "lucide-react";
import Logo from "@/components/Logo";

export default function SignUp() {
  const [step, setStep] = useState<'form' | 'otp'>('form');
  const [loading, setLoading] = useState(false);
  const [otpLoading, setOtpLoading] = useState(false);
  const [formData, setFormData] = useState({
    name: '',
    email: '',
    password: ''
  });
  const [otp, setOtp] = useState('');
  const { toast } = useToast();
  const { setUser } = useAuth();
  const navigate = useNavigate();
  // Sign-up needs an emailed code. When the server cannot send email it
  // says so (GET /auth/options) and the form explains it up front.
  const [signupClosed, setSignupClosed] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    api
      .get('/auth/options')
      .then((res) => {
        if (active && res.data?.signup === false) {
          setSignupClosed(res.data?.message || "Email verification isn't available yet, so new accounts can't be created right now.");
        }
      })
      .catch(() => {
        // Unknown: keep the form; the sign-up call reports any problem.
      });
    return () => {
      active = false;
    };
  }, []);

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const { name, value } = e.target;
    setFormData(prev => ({ ...prev, [name]: value }));
  };

  const handleSignUp = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    try {
      // Validate form
      if (!formData.name.trim() || !formData.email.trim() || !formData.password.trim()) {
        toast({
          title: "Missing Information",
          description: "Please fill in all fields before continuing.",
          variant: "destructive",
        });
        return;
      }

      if (formData.password.length < 6) {
        toast({
          title: "Weak Password",
          description: "Password must be at least 6 characters long.",
          variant: "destructive",
        });
        return;
      }

      const normalizedEmail = formData.email.trim().toLowerCase();

      // Make POST request to your backend API
      const response = await api.post('/auth/signup', {
        name: formData.name,
        email: normalizedEmail,
        password: formData.password,
      });

      const data = response.data;

      // If successful, move to OTP step
      setStep('otp');
      const successMessage = getResponseMessage(
        response,
        "Please check your email and enter the verification code."
      );
      toast({
        title: "Verification Email Sent",
        description: successMessage,
      });
    } catch (error: any) {
      console.error('SignUp error:', error);
      
      let errorMessage = 'An error occurred during sign up';

      if (error.response?.status === 503) {
        const message = error.response?.data?.message || "Email verification isn't available yet, so new accounts can't be created right now.";
        setSignupClosed(message);
        toast({ title: "Sign-up not available yet", description: message });
        return;
      }
      
      if (error.response?.data?.message) {
        errorMessage = error.response.data.message;
      } else if (error.response?.status === 400) {
        errorMessage = 'Invalid signup data. Please check your information.';
      } else if (error.response?.status === 409) {
        errorMessage = 'An account with this email already exists.';
      } else if (error.response?.status === 500) {
        errorMessage = 'Server error. Please try again later.';
      } else if (error.code === 'ERR_NETWORK') {
        errorMessage = 'Network error. Please check your internet connection and try again.';
      } else if (error.code === 'ECONNABORTED') {
        errorMessage = 'Request timeout. Please try again.';
      } else if (error.message) {
        errorMessage = error.message;
      }
      
      toast({
        title: "Sign Up Failed",
        description: errorMessage,
        variant: "destructive",
      });
    } finally {
      setLoading(false);
    }
  };

  const handleOTPVerification = async () => {
    setOtpLoading(true);

    try {
      if (!otp || otp.length !== 6) {
        toast({
          title: "Invalid Code",
          description: "Please enter the 6-digit verification code.",
          variant: "destructive",
        });
        return;
      }

      const normalizedEmail = formData.email.trim().toLowerCase();

      // Verify OTP with your backend API
      const response = await api.post('/auth/verifyOTP', {
        email: normalizedEmail,
        verificationCode: otp,
      });

      const data = response.data;

      // Store the token if provided by your backend
      if (data.token) {
        localStorage.setItem('authToken', data.token);
        // Store timestamp for 5-day expiry check
        const timestamp = Date.now();
        localStorage.setItem('authToken_created_at', timestamp.toString());
      }

      // Store user data and set user in context
      const userData = {
        id: data.user?.id || data.id || 'user-id',
        email: normalizedEmail,
        name: formData.name
      };
      
      localStorage.setItem('userData', JSON.stringify(userData));
      setUser(userData);

      // If successful, redirect to dashboard
      const successMessage = getResponseMessage(
        response,
        "Your account has been successfully created and verified."
      );
      toast({
        title: "Account Verified!",
        description: successMessage,
      });
      navigate('/dashboard');
    } catch (error: any) {
      console.error('OTP verification error:', error);
      console.error('Error response:', error.response?.data);
      console.error('Error status:', error.response?.status);
      
      const errorMessage = getErrorMessage(
        error,
        'Invalid verification code'
      );
      
      toast({
        title: "Verification Failed",
        description: errorMessage,
        variant: "destructive",
      });
    } finally {
      setOtpLoading(false);
    }
  };

  return (
    <div className="min-h-screen bg-background flex items-center justify-center p-4">
      <div className="w-full max-w-md space-y-6">
        {/* Header */}
        <div className="text-center space-y-4">
          <div className="flex justify-center">
            <Logo size="lg" />
          </div>
          <div>
            <h1 className="text-2xl font-bold">Create your account</h1>
            <p className="text-muted-foreground">
              {step === 'form' 
                ? 'Join thousands of creators using OnePrompt' 
                : 'Verify your email address'
              }
            </p>
          </div>
        </div>

        {/* Back Button */}
        {step === 'otp' && (
          <Button
            variant="ghost"
            onClick={() => setStep('form')}
            className="w-full"
          >
            <ArrowLeft className="w-4 h-4 mr-2" />
            Back to sign up
          </Button>
        )}

        {/* Main Card */}
        <Card>
          <CardHeader>
            <CardTitle className="text-center">
              {step === 'form' ? 'Sign Up' : 'Email Verification'}
            </CardTitle>
            <CardDescription className="text-center">
              {step === 'form' 
                ? 'Enter your details to get started' 
                : 'Enter the 6-digit code sent to your email'
              }
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {step === 'form' && signupClosed && (
              <div className="p-3 bg-amber-500/10 border border-amber-500/20 rounded-lg" role="status" data-testid="signup-unavailable">
                <p className="text-sm text-amber-600">{signupClosed}</p>
              </div>
            )}
            {step === 'form' ? (
              <form onSubmit={handleSignUp} className="space-y-4">
                <div className="space-y-2">
                  <Label htmlFor="name">Full Name</Label>
                  <div className="relative">
                    <User className="absolute left-3 top-3 h-4 w-4 text-muted-foreground" />
                    <Input
                      id="name"
                      name="name"
                      type="text"
                      placeholder="Enter your full name"
                      value={formData.name}
                      onChange={handleInputChange}
                      className="pl-10"
                      required
                    />
                  </div>
                </div>

                <div className="space-y-2">
                  <Label htmlFor="email">Email</Label>
                  <div className="relative">
                    <Mail className="absolute left-3 top-3 h-4 w-4 text-muted-foreground" />
                    <Input
                      id="email"
                      name="email"
                      type="email"
                      placeholder="Enter your email"
                      value={formData.email}
                      onChange={handleInputChange}
                      className="pl-10"
                      required
                    />
                  </div>
                </div>

                <div className="space-y-2">
                  <Label htmlFor="password">Password</Label>
                  <div className="relative">
                    <Lock className="absolute left-3 top-3 h-4 w-4 text-muted-foreground" />
                    <Input
                      id="password"
                      name="password"
                      type="password"
                      placeholder="Create a password"
                      value={formData.password}
                      onChange={handleInputChange}
                      className="pl-10"
                      required
                      minLength={6}
                    />
                  </div>
                </div>

                <Button type="submit" className="w-full" disabled={loading || !!signupClosed}>
                  {loading ? 'Creating Account...' : signupClosed ? 'Sign-up not available yet' : 'Create Account'}
                </Button>
              </form>
            ) : (
              <div className="space-y-4">
                <div className="space-y-2">
                  <Label>Verification Code</Label>
                  <div className="flex justify-center">
                    <InputOTP
                      maxLength={6}
                      value={otp}
                      onChange={setOtp}
                    >
                      <InputOTPGroup>
                        <InputOTPSlot index={0} />
                        <InputOTPSlot index={1} />
                        <InputOTPSlot index={2} />
                        <InputOTPSlot index={3} />
                        <InputOTPSlot index={4} />
                        <InputOTPSlot index={5} />
                      </InputOTPGroup>
                    </InputOTP>
                  </div>
                </div>

                <Button 
                  onClick={handleOTPVerification} 
                  className="w-full" 
                  disabled={otpLoading || otp.length !== 6}
                >
                  {otpLoading ? 'Verifying...' : 'Verify Email'}
                </Button>

                <div className="text-center text-sm text-muted-foreground">
                  Didn't receive the code? Please check your spam folder or wait a moment.
                </div>
              </div>
            )}

            <div className="text-center text-sm text-muted-foreground">
              Already have an account?{' '}
              <Link to="/login" className="text-primary hover:underline">
                Sign in
              </Link>
            </div>
          </CardContent>
        </Card>

        {/* Footer */}
        <div className="text-center text-xs text-muted-foreground">
          By creating an account, you agree to our Terms of Service and Privacy Policy.
        </div>
      </div>
    </div>
  );
}
