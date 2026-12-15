const { expect } = require('chai');
const { ethers } = require('hardhat');
const { loadFixture } = require('@nomicfoundation/hardhat-toolbox/network-helpers');
const vectors = require('./fixtures/handover-v1.json');

async function deployFixture() {
  const [deployer, admin, anchor, other] = await ethers.getSigners();
  const factory = await ethers.getContractFactory('PublicationRegistry', deployer);
  const registry = await factory.deploy(admin.address, anchor.address);
  return { factory, registry, deployer, admin, anchor, other };
}

describe('PublicationRegistry', function () {
  it('separates administration and anchoring from the deploying account', async function () {
    const { registry, deployer, admin, anchor, other } = await loadFixture(deployFixture);
    const adminRole = await registry.DEFAULT_ADMIN_ROLE();
    const anchorRole = await registry.ANCHOR_ROLE();
    expect(await registry.hasRole(adminRole, admin.address)).to.equal(true);
    expect(await registry.hasRole(anchorRole, anchor.address)).to.equal(true);
    for (const account of [deployer, admin, other]) {
      await expect(registry.connect(account).anchorBatch(1, vectors.root, 2))
        .to.be.revertedWithCustomError(registry, 'AccessControlUnauthorizedAccount')
        .withArgs(account.address, anchorRole);
    }
    await expect(registry.connect(anchor).grantRole(anchorRole, other.address))
      .to.be.revertedWithCustomError(registry, 'AccessControlUnauthorizedAccount');
  });

  it('rejects zero and shared deployment roles', async function () {
    const { factory, registry, admin, anchor } = await loadFixture(deployFixture);
    await expect(factory.deploy(ethers.ZeroAddress, anchor.address))
      .to.be.revertedWithCustomError(registry, 'InvalidRoleAccounts');
    await expect(factory.deploy(admin.address, ethers.ZeroAddress))
      .to.be.revertedWithCustomError(registry, 'InvalidRoleAccounts');
    await expect(factory.deploy(admin.address, admin.address))
      .to.be.revertedWithCustomError(registry, 'InvalidRoleAccounts');
  });

  it('records an append-only batch and verifies both fixed inclusion paths', async function () {
    const { registry, anchor } = await loadFixture(deployFixture);
    await expect(registry.connect(anchor).anchorBatch(1, vectors.root, 2))
      .to.emit(registry, 'BatchAnchored').withArgs(1, vectors.root, 2, anchor.address);
    const batch = await registry.getBatch(1);
    expect([batch.root, batch.count, batch.anchor]).to.deep.equal([vectors.root, 2n, anchor.address]);
    for (const version of vectors.versions) {
      expect(await registry.verifyBatchProof(1, version.leaf, version.proof)).to.equal(true);
      expect(await registry.verifyBatchProof(1, version.leaf, [version.leaf])).to.equal(false);
      expect(await registry.verifyBatchProof(42, version.leaf, version.proof)).to.equal(false);
    }
    expect(await registry.verifyBatchProof(42, ethers.ZeroHash, [])).to.equal(false);
    await expect(registry.connect(anchor).anchorBatch(1, vectors.versions[0].leaf, 1))
      .to.be.revertedWithCustomError(registry, 'BatchAlreadyExists').withArgs(1);
    expect((await registry.getBatch(1)).root).to.equal(vectors.root);
  });

  it('rejects zero fields and supports a single-leaf batch', async function () {
    const { registry, anchor } = await loadFixture(deployFixture);
    const leaf = vectors.versions[0].leaf;
    for (const args of [[0, leaf, 1], [1, ethers.ZeroHash, 1], [1, leaf, 0]]) {
      await expect(registry.connect(anchor).anchorBatch(...args))
        .to.be.revertedWithCustomError(registry, 'InvalidBatch');
    }
    await registry.connect(anchor).anchorBatch(1, leaf, 1);
    expect(await registry.verifyBatchProof(1, leaf, [])).to.equal(true);
  });

  it('keeps historical proofs valid after anchor rotation', async function () {
    const { registry, admin, anchor, other } = await loadFixture(deployFixture);
    const role = await registry.ANCHOR_ROLE();
    const { leaf, proof } = vectors.versions[0];
    await registry.connect(anchor).anchorBatch(1, vectors.root, 2);
    await registry.connect(admin).revokeRole(role, anchor.address);
    await registry.connect(admin).grantRole(role, other.address);
    await expect(registry.connect(anchor).anchorBatch(2, leaf, 1))
      .to.be.revertedWithCustomError(registry, 'AccessControlUnauthorizedAccount');
    await registry.connect(other).anchorBatch(2, leaf, 1);
    expect((await registry.getBatch(1)).anchor).to.equal(anchor.address);
    expect(await registry.verifyBatchProof(1, leaf, proof)).to.equal(true);
  });
});
