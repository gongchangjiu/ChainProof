const fs = require("fs");
const path = require("path");
const hre = require("hardhat");

async function main() {
  const signers = await hre.ethers.getSigners();
  const [deployer, ...students] = signers;

  console.log("部署账户（项目负责人）:", deployer.address);

  const Registry = await hre.ethers.getContractFactory("SubmissionRegistry");
  const registry = await Registry.deploy();
  await registry.waitForDeployment();
  const deployTx = registry.deploymentTransaction();
  const deployReceipt = deployTx ? await deployTx.wait() : null;
  const genesisBlock = await hre.ethers.provider.getBlock(0);

  const address = await registry.getAddress();
  console.log("合约地址:", address);

  const studentRole = await registry.STUDENT_ROLE();
  const teacherRole = await registry.TEACHER_ROLE();

  // 部署者已是管理员和项目负责人，其余本地账户授权为研究者，方便直接演示。
  // 使用 grantStudent 而不是 grantRole，确保同时产生 StudentAuthorized 事件，供后端索引。
  for (const student of students.slice(0, 5)) {
    const tx = await registry.grantStudent(student.address);
    await tx.wait();
    console.log("已授权研究者:", student.address);
  }

  const artifact = await hre.artifacts.readArtifact("SubmissionRegistry");
  const chainName =
    process.env.CHAIN_NAME ||
    (hre.network.name === "localhost" || hre.network.name === "hardhat"
      ? "Hardhat Local"
      : hre.network.name);

  const deployment = {
    address,
    chainId: Number(hre.network.config.chainId || 31337),
    network: hre.network.name,
    chainName,
    rpcUrl: hre.network.config.url || "http://127.0.0.1:8545",
    deploymentBlock: deployReceipt ? Number(deployReceipt.blockNumber) : 0,
    deploymentBlockHash: deployReceipt ? deployReceipt.blockHash : "",
    genesisHash: genesisBlock ? genesisBlock.hash : "",
    deployedAt: new Date().toISOString(),
    teacherRole,
    studentRole,
    abi: artifact.abi
  };

  const outDir = path.join(__dirname, "..", "src");
  fs.mkdirSync(outDir, { recursive: true });
  fs.writeFileSync(
    path.join(outDir, "deployment.json"),
    JSON.stringify(deployment, null, 2),
    "utf8"
  );

  console.log("部署信息已写入 src/deployment.json");
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
