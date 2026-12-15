import { readFile } from 'node:fs/promises';
import { verifyHandover } from '../src/lib/handover-verifier.mjs';

const [pdfFile, credentialFile, trustFile, rpcUrl, parentFile, ...extra] = process.argv.slice(2);
if (!pdfFile || !credentialFile || !trustFile || !rpcUrl || extra.length) {
  console.error('用法：node scripts/verify-handover.mjs 原件.pdf 凭证.json 可信配置.json RPC地址 [父版凭证.json]');
  process.exitCode = 2;
} else {
  try {
    const parse = async (file) => JSON.parse((await readFile(file, 'utf8')).replace(/^\uFEFF/, ''));
    const [pdf, credential, trust, parentCredential] = await Promise.all([
      readFile(pdfFile), parse(credentialFile), parse(trustFile), parentFile && parse(parentFile),
    ]);
    const report = await verifyHandover({ pdf, credential, trust, rpcUrl, parentCredential });
    console.log(JSON.stringify(report, null, 2));
    process.exitCode = { verified: 0, mismatch: 1, unavailable: 2 }[report.status];
  } catch (error) {
    console.error(`无法读取核验输入：${error.message}`);
    process.exitCode = 2;
  }
}
