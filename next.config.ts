import type { NextConfig } from "next";
import path from "node:path";

const nextConfig: NextConfig = {
  output: "standalone",
  cacheComponents: true,
  partialPrefetching: true,
  async rewrites() {
    const goApiBase = process.env.GO_API_BASE ?? "http://127.0.0.1:8080";
    return [
      {
        source: "/api/:path*",
        destination: `${goApiBase}/api/:path*`,
      },
    ];
  },
  turbopack: {
    root: path.resolve("."),
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
