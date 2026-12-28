const { getDefaultConfig } = require("expo/metro-config");

const config = getDefaultConfig(__dirname);
// The two builds must not share their cache.
config.cacheVersion = process.env.TUTTI_COVER ? "cover" : "product";
module.exports = config;
