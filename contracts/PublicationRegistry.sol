// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {MerkleProof} from "@openzeppelin/contracts/utils/cryptography/MerkleProof.sol";

/// @notice Append-only batch anchors for ChainProof handover credentials.
contract PublicationRegistry is AccessControl {
    bytes32 public constant ANCHOR_ROLE = keccak256("ANCHOR_ROLE");

    struct Batch {
        bytes32 root;
        uint32 count;
        address anchor;
    }

    mapping(uint256 => Batch) private _batches;

    error InvalidRoleAccounts();
    error InvalidBatch();
    error BatchAlreadyExists(uint256 batchId);

    event BatchAnchored(uint256 indexed batchId, bytes32 indexed root, uint32 count, address indexed anchor);

    constructor(address administrator, address anchor) {
        if (administrator == address(0) || anchor == address(0) || administrator == anchor) {
            revert InvalidRoleAccounts();
        }
        _grantRole(DEFAULT_ADMIN_ROLE, administrator);
        _grantRole(ANCHOR_ROLE, anchor);
    }

    function anchorBatch(uint256 batchId, bytes32 root, uint32 count) external onlyRole(ANCHOR_ROLE) {
        if (batchId == 0 || root == bytes32(0) || count == 0) revert InvalidBatch();
        if (_batches[batchId].count != 0) revert BatchAlreadyExists(batchId);
        _batches[batchId] = Batch(root, count, msg.sender);
        emit BatchAnchored(batchId, root, count, msg.sender);
    }

    function getBatch(uint256 batchId) external view returns (Batch memory) {
        return _batches[batchId];
    }

    /// @dev The verifier checks the version data and institution signatures separately.
    function verifyBatchProof(uint256 batchId, bytes32 leaf, bytes32[] calldata proof) external view returns (bool) {
        Batch storage batch = _batches[batchId];
        return batch.count != 0 && MerkleProof.verifyCalldata(proof, batch.root, leaf);
    }
}
