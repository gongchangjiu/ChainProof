require("@nomicfoundation/hardhat-toolbox");

const { subtask } = require("hardhat/config");
const { TASK_COMPILE_SOLIDITY_GET_SOLC_BUILD } = require("hardhat/builtin-tasks/task-names");

// 使用 npm 安装的本地 solc，避免从 binaries.soliditylang.org 下载编译器。
subtask(TASK_COMPILE_SOLIDITY_GET_SOLC_BUILD, async (args, hre, runSuper) => {
  if (args.solcVersion === "0.8.24") {
    return {
      compilerPath: require.resolve("solc/soljson.js"),
      isSolcJs: true,
      version: "0.8.24",
      longVersion: "0.8.24+commit.e11b9ed9"
    };
  }
  return runSuper();
});

const compiler = (evmVersion) => ({
  version: "0.8.24",
  settings: { optimizer: { enabled: true, runs: 200 }, evmVersion, viaIR: true }
});

module.exports = {
  solidity: {
    compilers: [compiler("cancun")],
    overrides: { "contracts/PublicationRegistry.sol": compiler("berlin") }
  },
  networks: {
    hardhat: {
      chainId: 31337
    },
    localhost: {
      url: "http://127.0.0.1:8545",
      chainId: 31337
    },
    handoverLocal: {
      url: process.env.HANDOVER_RPC_URL || "http://127.0.0.1:18545",
      chainId: 31337
    },
    handoverBesu: {
      url: process.env.HANDOVER_RPC_URL || "http://127.0.0.1:18545",
      chainId: Number(process.env.HANDOVER_CHAIN_ID || "13371"),
      accounts: process.env.HANDOVER_DEPLOYER_KEY ? [process.env.HANDOVER_DEPLOYER_KEY] : []
    }
  }
};
