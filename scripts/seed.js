const fs = require("fs");
const path = require("path");
const hre = require("hardhat");

const DAY = 24 * 60 * 60;

async function main() {
  const deploymentPath = path.join(__dirname, "..", "src", "deployment.json");
  if (!fs.existsSync(deploymentPath)) {
    throw new Error("未找到 src/deployment.json，请先运行 npm run deploy:local");
  }

  const deployment = JSON.parse(fs.readFileSync(deploymentPath, "utf8"));
  const signers = await hre.ethers.getSigners();
  const [teacher, student1, student2, student3] = signers;

  const registry = await hre.ethers.getContractAt(
    "SubmissionRegistry",
    deployment.address,
    teacher
  );

  const chainId = Number((await hre.ethers.provider.getNetwork()).chainId);
  const domain = {
    name: "ChainProof",
    version: "1",
    chainId,
    verifyingContract: deployment.address
  };
  const types = {
    SubmitRequest: [
      { name: "assignmentId", type: "uint256" },
      { name: "fileHash", type: "bytes32" },
      { name: "fileName", type: "string" },
      { name: "uri", type: "string" },
      { name: "nonce", type: "uint256" },
      { name: "deadline", type: "uint256" }
    ]
  };

  async function latestTime() {
    const block = await hre.ethers.provider.getBlock("latest");
    return block.timestamp;
  }

  async function submitAs(signer, assignmentId, content, fileName, uri) {
    // 演示用 keccak256 哈希，仅用于展示状态；真实前端提交使用文件 SHA-256
    const fileHash = hre.ethers.keccak256(hre.ethers.toUtf8Bytes(content));
    const nonce = await registry.nonces(signer.address);
    const deadline = (await latestTime()) + 3600;
    const value = {
      assignmentId: BigInt(assignmentId),
      fileHash,
      fileName,
      uri,
      nonce,
      deadline: BigInt(deadline)
    };
    const signature = await signer.signTypedData(domain, types, value);
    const tx = await registry
      .connect(signer)
      .submit(
        value.assignmentId,
        value.fileHash,
        value.fileName,
        value.uri,
        value.nonce,
        value.deadline,
        signature
      );
    await tx.wait();
    console.log(`提交完成: ${fileName} -> ${signer.address}`);
    return fileHash;
  }

  console.log("创建作业...");
  const now = await latestTime();
  await (
    await registry.createAssignment(
      "区块链技术与应用 · 期末大作业",
      "区块链技术与应用",
      now + 7 * DAY
    )
  ).wait();
  await (
    await registry.createAssignment(
      "科研论文初稿 · 优先权存证",
      "科研训练",
      0
    )
  ).wait();
  const overdueDeadline = (await latestTime()) + 3;
  await (
    await registry.createAssignment(
      "逾期演示 · 已截止作业",
      "区块链技术与应用",
      overdueDeadline
    )
  ).wait();
  console.log("作业创建完成");

  const sharedContent =
    "基于区块链时间戳的作业优先权存证方案：文件哈希上链，签名绑定身份。";
  const sharedHash = await submitAs(
    student1,
    1,
    sharedContent,
    "区块链溯源方案设计.pdf",
    "https://caiyun.example.edu/works/1001"
  );
  await submitAs(
    student2,
    1,
    "另一份独立完成的作业，内容与前者不同，用于展示正常提交。",
    "区块链课程作业_独立完成.pdf",
    "https://caiyun.example.edu/works/1002"
  );

  await submitAs(
    student2,
    1,
    sharedContent,
    "区块链溯源方案设计_复制版.pdf",
    "https://caiyun.example.edu/works/1003"
  );

  // 作业 #3 的截止时间只比创建时间晚 3 秒；等待过期后再提交，
  // 逾期记录使用真实区块时间，链上时钟不会领先本机。
  await new Promise((resolve) => setTimeout(resolve, 4000));

  await submitAs(
    student3,
    3,
    "这是一份在截止时间之后提交的作业，用于演示逾期标记。",
    "逾期提交示例.pdf",
    "https://caiyun.example.edu/works/3001"
  );

  await submitAs(
    student3,
    2,
    "科研论文初稿：区块链存证在学术优先权中的应用研究。",
    "科研论文初稿_v1.docx",
    "https://caiyun.example.edu/research/2001"
  );

  const stats = await registry.getStats();
  console.log("种子数据统计:", {
    assignments: Number(stats[0]),
    submissions: Number(stats[1]),
    batches: Number(stats[2]),
    duplicates: Number(stats[3])
  });
  console.log("第一份作业哈希:", sharedHash);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
