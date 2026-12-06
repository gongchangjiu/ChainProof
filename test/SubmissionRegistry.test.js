const { expect } = require("chai");
const { ethers } = require("hardhat");
const { loadFixture, time } = require("@nomicfoundation/hardhat-toolbox/network-helpers");

const TYPES = {
  SubmitRequest: [
    { name: "assignmentId", type: "uint256" },
    { name: "fileHash", type: "bytes32" },
    { name: "fileName", type: "string" },
    { name: "uri", type: "string" },
    { name: "nonce", type: "uint256" },
    { name: "deadline", type: "uint256" }
  ]
};

async function deployFixture() {
  const [teacher, student1, student2, outsider] = await ethers.getSigners();
  const Registry = await ethers.getContractFactory("SubmissionRegistry");
  const registry = await Registry.deploy();
  await registry.waitForDeployment();

  const studentRole = await registry.STUDENT_ROLE();
  await registry.grantRole(studentRole, student1.address);
  await registry.grantRole(studentRole, student2.address);

  return { registry, teacher, student1, student2, outsider, studentRole };
}

async function getDomain(registry) {
  const chainId = (await ethers.provider.getNetwork()).chainId;
  return {
    name: "ChainProof",
    version: "1",
    chainId,
    verifyingContract: await registry.getAddress()
  };
}

async function createAssignment(registry, teacher, deadline = 0) {
  const tx = await registry
    .connect(teacher)
    .createAssignment("期末大作业", "区块链技术与应用", deadline);
  await tx.wait();
  return await registry.assignmentCount();
}

async function buildSubmission(registry, signer, assignmentId, fileName, content, uri = "") {
  const fileHash = ethers.keccak256(ethers.toUtf8Bytes(content));
  const nonce = await registry.nonces(signer.address);
  const deadline = BigInt((await time.latest()) + 3600);
  const payload = {
    assignmentId: BigInt(assignmentId),
    fileHash,
    fileName,
    uri,
    nonce,
    deadline
  };
  const signature = await signer.signTypedData(await getDomain(registry), TYPES, payload);
  return { payload, signature, fileHash };
}

async function submitAs(registry, signer, assignmentId, fileName, content, uri = "") {
  const { payload, signature } = await buildSubmission(
    registry,
    signer,
    assignmentId,
    fileName,
    content,
    uri
  );
  const tx = await registry
    .connect(signer)
    .submit(
      payload.assignmentId,
      payload.fileHash,
      payload.fileName,
      payload.uri,
      payload.nonce,
      payload.deadline,
      signature
    );
  await tx.wait();
  return payload;
}

function hashPair(a, b) {
  return BigInt(a) < BigInt(b)
    ? ethers.keccak256(ethers.concat([a, b]))
    : ethers.keccak256(ethers.concat([b, a]));
}

describe("SubmissionRegistry", function () {
  it("教师可以创建作业，学生不能创建", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);

    await expect(registry.connect(teacher).createAssignment("作业一", "课程", 0))
      .to.emit(registry, "AssignmentCreated");

    const assignment = await registry.getAssignment(1);
    expect(assignment.title).to.equal("作业一");
    expect(assignment.course).to.equal("课程");
    expect(assignment.active).to.equal(true);

    await expect(
      registry.connect(student1).createAssignment("越权作业", "课程", 0)
    ).to.be.revertedWithCustomError(registry, "AccessControlUnauthorizedAccount");
  });

  it("有效 EIP-712 签名可以完成存证并记录哈希", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    const payload = await submitAs(
      registry,
      student1,
      assignmentId,
      "论文.pdf",
      "hello chainproof",
      "https://example.com/file"
    );

    const submission = await registry.getSubmission(1);
    expect(Number(submission.id)).to.equal(1);
    expect(submission.assignmentId).to.equal(assignmentId);
    expect(submission.submitter).to.equal(student1.address);
    expect(submission.fileHash).to.equal(payload.fileHash);
    expect(submission.fileName).to.equal("论文.pdf");
    expect(submission.uri).to.equal("https://example.com/file");
    expect(submission.duplicate).to.equal(false);
    expect(submission.late).to.equal(false);

    expect(await registry.hashRecorded(payload.fileHash)).to.equal(true);
    expect(Number(await registry.firstSubmissionIdByHash(payload.fileHash))).to.equal(1);
    expect(Number(await registry.nonces(student1.address))).to.equal(1);

    const first = await registry.getFirstSubmissionByHash(payload.fileHash);
    expect(Number(first.id)).to.equal(1);
    expect(first.submitter).to.equal(student1.address);
  });

  it("同一签名不能重放", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    const { payload, signature } = await buildSubmission(
      registry,
      student1,
      assignmentId,
      "论文.pdf",
      "replay test"
    );

    await registry
      .connect(student1)
      .submit(
        payload.assignmentId,
        payload.fileHash,
        payload.fileName,
        payload.uri,
        payload.nonce,
        payload.deadline,
        signature
      );

    await expect(
      registry
        .connect(student1)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("invalid nonce");
  });

  it("签名者与提交者不一致时拒绝", async function () {
    const { registry, teacher, student1, student2 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    const { payload, signature } = await buildSubmission(
      registry,
      student1,
      assignmentId,
      "论文.pdf",
      "wrong signer"
    );

    await expect(
      registry
        .connect(student2)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("invalid signature");
  });

  it("未授权账户不能提交", async function () {
    const { registry, teacher, outsider } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    const { payload, signature } = await buildSubmission(
      registry,
      outsider,
      assignmentId,
      "论文.pdf",
      "outsider"
    );

    await expect(
      registry
        .connect(outsider)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("not authorized student");
  });

  it("相同文件哈希会被标记为重复", async function () {
    const { registry, teacher, student1, student2 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    await submitAs(registry, student1, assignmentId, "A.pdf", "same content");
    await submitAs(registry, student2, assignmentId, "B.pdf", "same content");

    const second = await registry.getSubmission(2);
    expect(second.duplicate).to.equal(true);
    expect(Number(await registry.duplicateCount())).to.equal(1);
    expect(Number(await registry.firstSubmissionIdByHash(second.fileHash))).to.equal(1);
  });

  it("超过截止时间会标记为逾期，但仍可存证", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const deadline = (await time.latest()) + 100;
    const assignmentId = await createAssignment(registry, teacher, deadline);

    await time.increase(200);
    await submitAs(registry, student1, assignmentId, "迟交.pdf", "late content");

    const submission = await registry.getSubmission(1);
    expect(submission.late).to.equal(true);
  });

  it("教师可以批量锚定 Merkle 根并验证证明", async function () {
    const { registry, teacher } = await loadFixture(deployFixture);
    const coder = ethers.AbiCoder.defaultAbiCoder();
    const leaf1 = ethers.keccak256(
      ethers.keccak256(
        coder.encode(
          ["uint256", "uint256", "bytes32", "address", "uint64"],
          [1, 1, ethers.id("file-1"), teacher.address, 1000]
        )
      )
    );
    const leaf2 = ethers.keccak256(
      ethers.keccak256(
        coder.encode(
          ["uint256", "uint256", "bytes32", "address", "uint64"],
          [2, 1, ethers.id("file-2"), teacher.address, 1001]
        )
      )
    );
    const root = hashPair(leaf1, leaf2);

    await expect(registry.connect(teacher).anchorBatch(root, 2))
      .to.emit(registry, "BatchAnchored");

    const batch = (await registry.getBatches())[0];
    expect(Number(batch.id)).to.equal(1);
    expect(batch.root).to.equal(root);
    expect(Number(batch.count)).to.equal(2);

    expect(await registry.verifyBatchProof(1, leaf1, [leaf2])).to.equal(true);
    expect(await registry.verifyBatchProof(1, leaf2, [leaf1])).to.equal(true);
    expect(await registry.verifyBatchProof(1, leaf1, [leaf1])).to.equal(false);
    expect(await registry.verifyBatchProof(99, leaf1, [leaf2])).to.equal(false);
  });

  it("学生不能锚定批次", async function () {
    const { registry, student1 } = await loadFixture(deployFixture);
    await expect(
      registry.connect(student1).anchorBatch(ethers.id("root"), 1)
    ).to.be.revertedWithCustomError(registry, "AccessControlUnauthorizedAccount");
  });

  it("教师可以授权和撤销学生", async function () {
    const { registry, teacher, outsider } = await loadFixture(deployFixture);
    const studentRole = await registry.STUDENT_ROLE();

    await registry.connect(teacher).grantStudent(outsider.address);
    expect(await registry.hasRole(studentRole, outsider.address)).to.equal(true);

    await registry.connect(teacher).revokeStudent(outsider.address);
    expect(await registry.hasRole(studentRole, outsider.address)).to.equal(false);
  });

  it("C-12 无截止时间的作业提交不标记逾期", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher, 0);

    await submitAs(registry, student1, assignmentId, "长期作业.txt", "no deadline");
    const submission = await registry.getSubmission(1);
    expect(submission.late).to.equal(false);
  });

  it("C-13 关闭作业后拒绝提交", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);
    await registry.connect(teacher).setAssignmentActive(assignmentId, false);

    const { payload, signature } = await buildSubmission(
      registry,
      student1,
      assignmentId,
      "关闭后提交.txt",
      "closed assignment"
    );
    await expect(
      registry
        .connect(student1)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("assignment closed");
  });

  it("C-14 不存在的作业拒绝提交", async function () {
    const { registry, student1 } = await loadFixture(deployFixture);
    const { payload, signature } = await buildSubmission(
      registry,
      student1,
      999,
      "不存在作业.txt",
      "missing assignment"
    );
    await expect(
      registry
        .connect(student1)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("assignment not found");
  });

  it("C-15 未记录的哈希返回零值结构", async function () {
    const { registry } = await loadFixture(deployFixture);
    const first = await registry.getFirstSubmissionByHash(ethers.id("never-recorded"));
    expect(Number(first.id)).to.equal(0);
    expect(first.submitter).to.equal(ethers.ZeroAddress);
    expect(first.fileHash).to.equal(ethers.ZeroHash);
  });

  it("C-16 重复事件返回首次记录编号", async function () {
    const { registry, teacher, student1, student2 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);
    await submitAs(registry, student1, assignmentId, "A.txt", "event duplicate");

    const { payload, signature } = await buildSubmission(
      registry,
      student2,
      assignmentId,
      "B.txt",
      "event duplicate"
    );
    await expect(
      registry
        .connect(student2)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    )
      .to.emit(registry, "DuplicateDetected")
      .withArgs(payload.fileHash, 1, 2, student2.address);
  });

  it("C-17/C-18 单叶子批次与空证明/空参数校验", async function () {
    const { registry, teacher } = await loadFixture(deployFixture);
    const leaf = ethers.keccak256(ethers.toUtf8Bytes("single-leaf"));

    await registry.connect(teacher).anchorBatch(leaf, 1);
    expect(await registry.verifyBatchProof(1, leaf, [])).to.equal(true);
    expect(await registry.verifyBatchProof(2, leaf, [])).to.equal(false);

    await expect(
      registry.connect(teacher).anchorBatch(ethers.ZeroHash, 1)
    ).to.be.revertedWith("empty root");
    await expect(
      registry.connect(teacher).anchorBatch(leaf, 0)
    ).to.be.revertedWith("empty batch");
  });

  it("C-19 多学生多作业的索引查询互不混淆", async function () {
    const { registry, teacher, student1, student2 } = await loadFixture(deployFixture);
    const assignment1 = await createAssignment(registry, teacher);
    const assignment2 = await createAssignment(registry, teacher);

    await submitAs(registry, student1, assignment1, "a1-s1.txt", "a1-s1");
    await submitAs(registry, student2, assignment1, "a1-s2.txt", "a1-s2");
    await submitAs(registry, student1, assignment2, "a2-s1.txt", "a2-s1");

    const list1 = await registry.getSubmissionsByAssignment(assignment1);
    const list2 = await registry.getSubmissionsByAssignment(assignment2);
    expect(list1.length).to.equal(2);
    expect(list2.length).to.equal(1);
    expect(list1[0].submitter).to.equal(student1.address);
    expect(list1[1].submitter).to.equal(student2.address);
    expect(list2[0].fileName).to.equal("a2-s1.txt");
    expect((await registry.getSubmissionsByAssignment(999)).length).to.equal(0);
  });

  it("C-21 签名截止时间过期后拒绝提交", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    const fileHash = ethers.keccak256(ethers.toUtf8Bytes("expired signature"));
    const nonce = await registry.nonces(student1.address);
    const deadline = BigInt((await time.latest()) + 10);
    const payload = {
      assignmentId: BigInt(assignmentId),
      fileHash,
      fileName: "expired.txt",
      uri: "",
      nonce,
      deadline
    };
    const signature = await student1.signTypedData(
      await getDomain(registry),
      TYPES,
      payload
    );

    await time.increase(30);
    await expect(
      registry
        .connect(student1)
        .submit(
          payload.assignmentId,
          payload.fileHash,
          payload.fileName,
          payload.uri,
          payload.nonce,
          payload.deadline,
          signature
        )
    ).to.be.revertedWith("signature expired");
  });

  it("C-20 批量查询与最近记录限制", async function () {
    const { registry, teacher, student1 } = await loadFixture(deployFixture);
    const assignmentId = await createAssignment(registry, teacher);

    for (let index = 0; index < 12; index += 1) {
      await submitAs(
        registry,
        student1,
        assignmentId,
        `f-${index}.txt`,
        `bulk-content-${index}`
      );
    }

    const all = await registry.getAllSubmissions();
    expect(all.length).to.equal(12);
    expect(Number(all[11].id)).to.equal(12);

    const recent = await registry.getRecentSubmissions(5);
    expect(recent.length).to.equal(5);
    expect(Number(recent[4].id)).to.equal(12);
    expect(recent[4].fileName).to.equal("f-11.txt");
  });
});
