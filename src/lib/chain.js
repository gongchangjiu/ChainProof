import { BrowserProvider, Contract, JsonRpcProvider } from "ethers";
import deployment from "../deployment.json";
import { SUBMISSION_REGISTRY_ABI } from "./submission-abi";

export const EXPECTED_CHAIN_ID = Number(deployment.chainId || 31337);
export const RPC_URL = deployment.rpcUrl || "http://127.0.0.1:8545";
export const CONTRACT_ADDRESS = deployment.address || "";
export const CONTRACT_ABI =
  Array.isArray(deployment.abi) && deployment.abi.length > 0
    ? deployment.abi
    : SUBMISSION_REGISTRY_ABI;
export const DEPLOYMENT_BLOCK = Number(deployment.deploymentBlock || 0);
export const CHAIN_NAME =
  deployment.chainName ||
  (deployment.network === "localhost" ? "Hardhat Local" : deployment.network || "留证链");
export const DEPLOYMENT = deployment;

export const hasDeployment =
  Boolean(CONTRACT_ADDRESS) && CONTRACT_ADDRESS.startsWith("0x") && CONTRACT_ABI.length > 0;

export function createReadProvider() {
  return new JsonRpcProvider(RPC_URL);
}

export function createReadContract(provider) {
  return new Contract(CONTRACT_ADDRESS, CONTRACT_ABI, provider);
}

export async function connectWallet({ request = true } = {}) {
  if (!window.ethereum) {
    throw new Error("未检测到 MetaMask，请先安装浏览器钱包");
  }

  const provider = new BrowserProvider(window.ethereum);

  if (request) {
    await provider.send("eth_requestAccounts", []);
  } else {
    const accounts = await provider.send("eth_accounts", []);
    if (!accounts || accounts.length === 0) return null;
  }

  const signer = await provider.getSigner();
  const account = await signer.getAddress();
  const network = await provider.getNetwork();

  return {
    provider,
    signer,
    account,
    chainId: Number(network.chainId)
  };
}

export async function switchToExpectedChain() {
  if (!window.ethereum) throw new Error("未检测到 MetaMask");

  const chainIdHex = `0x${EXPECTED_CHAIN_ID.toString(16)}`;

  try {
    await window.ethereum.request({
      method: "wallet_switchEthereumChain",
      params: [{ chainId: chainIdHex }]
    });
  } catch (error) {
    if (error?.code === 4902) {
      await window.ethereum.request({
        method: "wallet_addEthereumChain",
        params: [
          {
            chainId: chainIdHex,
            chainName: CHAIN_NAME,
            nativeCurrency: { name: "Ether", symbol: "ETH", decimals: 18 },
            rpcUrls: [RPC_URL]
          }
        ]
      });
      return;
    }
    throw error;
  }
}

export function normalizeAssignment(raw) {
  return {
    id: Number(raw.id ?? raw[0] ?? 0),
    title: raw.title ?? raw[1] ?? "",
    course: raw.course ?? raw[2] ?? "",
    deadline: Number(raw.deadline ?? raw[3] ?? 0),
    createdAt: Number(raw.createdAt ?? raw[4] ?? 0),
    creator: raw.creator ?? raw[5] ?? "",
    active: Boolean(raw.active ?? raw[6] ?? false)
  };
}

export function normalizeSubmission(raw) {
  if (!raw) return null;
  const id = Number(raw.id ?? raw[0] ?? 0);
  if (!id) return null;

  return {
    id,
    assignmentId: Number(raw.assignmentId ?? raw[1] ?? 0),
    submitter: raw.submitter ?? raw[2] ?? "",
    fileHash: raw.fileHash ?? raw[3] ?? "",
    fileName: raw.fileName ?? raw[4] ?? "",
    uri: raw.uri ?? raw[5] ?? "",
    timestamp: Number(raw.timestamp ?? raw[6] ?? 0),
    late: Boolean(raw.late ?? raw[7] ?? false),
    duplicate: Boolean(raw.duplicate ?? raw[8] ?? false)
  };
}

export function normalizeBatch(raw) {
  return {
    id: Number(raw.id ?? raw[0] ?? 0),
    root: raw.root ?? raw[1] ?? "",
    count: Number(raw.count ?? raw[2] ?? 0),
    timestamp: Number(raw.timestamp ?? raw[3] ?? 0),
    anchor: raw.anchor ?? raw[4] ?? ""
  };
}

export function normalizeStats(raw) {
  return {
    assignments: Number(raw?.[0] ?? raw?.assignments ?? 0),
    submissions: Number(raw?.[1] ?? raw?.submissions ?? 0),
    batches: Number(raw?.[2] ?? raw?.batches ?? 0),
    duplicates: Number(raw?.[3] ?? raw?.duplicates ?? 0)
  };
}
