import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Set by the Dockerfile: the image only takes the files that the server needs
  output: process.env.NEXT_STANDALONE ? "standalone" : undefined,
};

export default nextConfig;
