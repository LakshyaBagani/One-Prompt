export const getResponseMessage = (
  response: any,
  fallback: string
): string => {
  if (!response) return fallback;
  if (typeof response?.data?.message === "string") {
    return response.data.message;
  }
  if (typeof response?.message === "string") {
    return response.message;
  }
  return fallback;
};

export const getErrorMessage = (error: any, fallback: string): string => {
  if (!error) return fallback;
  if (typeof error?.response?.data?.message === "string") {
    return error.response.data.message;
  }
  if (typeof error?.response?.data?.error === "string") {
    return error.response.data.error;
  }
  if (typeof error?.message === "string") {
    return error.message;
  }
  if (typeof error === "string") {
    return error;
  }
  return fallback;
};

