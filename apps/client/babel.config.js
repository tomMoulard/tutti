/** With TUTTI_COVER, the build counts which code the browser tests run. */
module.exports = (api) => {
  api.cache.using(() => process.env.TUTTI_COVER);
  return {
    presets: ["babel-preset-expo"],
    plugins: process.env.TUTTI_COVER
      ? [["istanbul", { cwd: __dirname, include: ["src/**"], exclude: ["src/gen/**"], extension: [".ts", ".tsx"] }]]
      : [],
  };
};
