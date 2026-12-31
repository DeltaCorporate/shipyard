import type { Metadata } from "next";
import { Inter } from "next/font/google";
import "./globals.css";
import { TokenPrompt } from "@/components/TokenPrompt";

const inter = Inter({
  subsets: ["latin"],
  variable: "--font-sans",
});

export const metadata: Metadata = {
  title: "Shipyard - Kubernetes PaaS Dashboard",
  description: "Modern Kubernetes Platform as a Service dashboard for deploying and monitoring applications",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" suppressHydrationWarning>
      <body className={`${inter.variable} font-sans antialiased`}>
        {children}
        <TokenPrompt />
      </body>
    </html>
  );
}
