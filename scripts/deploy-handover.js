const fs = require('node:fs/promises');
const path = require('node:path');
const hre = require('hardhat');

async function main() {
  const { ethers, network } = hre;
  if (network.name === 'hardhat') {
    throw new Error('Choose a persistent Hardhat RPC network for handover deployment');
  }

  const [deployer, localAnchor] = await ethers.getSigners();
  if (!deployer) throw new Error('No deployment signer is configured');
  const local = network.name === 'handoverLocal';
  const administrator = ethers.getAddress(process.env.HANDOVER_ADMIN_ADDRESS || (local ? deployer.address : ''));
  const anchor = ethers.getAddress(process.env.HANDOVER_ANCHOR_ADDRESS || (local ? localAnchor?.address ?? '' : ''));
  if (administrator === ethers.ZeroAddress || anchor === ethers.ZeroAddress || administrator === anchor) {
    throw new Error('Configure two distinct nonzero addresses for administration and anchoring');
  }

  const genesis = await ethers.provider.getBlock(0);
  if (!genesis?.hash) throw new Error('Unable to identify the deployment network');
  const actualNetwork = await ethers.provider.getNetwork();
  const factory = await ethers.getContractFactory('PublicationRegistry', deployer);
  const registry = await factory.deploy(administrator, anchor);
  await registry.waitForDeployment();
  const tx = registry.deploymentTransaction();
  const receipt = await tx.wait();
  if (receipt?.status !== 1) throw new Error('PublicationRegistry deployment failed');

  const artifact = await hre.artifacts.readArtifact('PublicationRegistry');
  const manifest = {
    schemaVersion: 1,
    chainId: actualNetwork.chainId.toString(),
    genesisHash: genesis.hash,
    address: await registry.getAddress(),
    deploymentTxHash: tx.hash,
    deploymentBlock: receipt.blockNumber,
    deploymentBlockHash: receipt.blockHash,
    administrator,
    anchor,
    abi: artifact.abi,
  };

  const destination = path.resolve(process.env.HANDOVER_DEPLOYMENT_FILE ||
    path.join(__dirname, '..', 'handover-deployments', `${network.name}.json`));
  await fs.mkdir(path.dirname(destination), { recursive: true });
  const temporary = `${destination}.${process.pid}.tmp`;
  await fs.writeFile(temporary, `${JSON.stringify(manifest, null, 2)}\n`, { flag: 'wx' });
  try {
    await fs.rename(temporary, destination);
  } finally {
    await fs.rm(temporary, { force: true });
  }
  console.log(`PublicationRegistry ${manifest.address} · ${destination}`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
