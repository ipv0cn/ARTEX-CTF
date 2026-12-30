import packageJson from "../../package.json";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "ARTEX",
  version: packageJson.version,
  copyright: `© ${currentYear}, ARTEX.`,
  meta: {
    title: "ARTEX — CTF 解题工作台",
    description: "CTF 题目管理、解题尝试与 Flag 跟踪工作台",
  },
};
