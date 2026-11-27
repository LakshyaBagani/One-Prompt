import React from 'react';

export default function Test() {
  return (
    <div className="min-h-screen bg-background text-foreground p-8">
      <h1 className="text-4xl font-bold text-center">Test Page</h1>
      <p className="text-center mt-4">If you can see this, basic routing is working!</p>
      <div className="mt-8 p-4 bg-card rounded-lg">
        <h2 className="text-2xl font-semibold mb-4">Current Status:</h2>
        <ul className="space-y-2">
          <li>✅ React is working</li>
          <li>✅ Tailwind CSS is working</li>
          <li>✅ Basic routing is working</li>
        </ul>
      </div>
    </div>
  );
}
