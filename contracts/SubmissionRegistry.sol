// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import {AccessControl} from "@openzeppelin/contracts/access/AccessControl.sol";
import {EIP712} from "@openzeppelin/contracts/utils/cryptography/EIP712.sol";
import {ECDSA} from "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import {MerkleProof} from "@openzeppelin/contracts/utils/cryptography/MerkleProof.sol";

/**
 * @title SubmissionRegistry
 * @notice 作业与科研成果的优先权存证合约。
 *         文件本身不上链，只记录文件哈希、提交者、作业编号与区块时间戳。
 *         提交者需要用钱包对提交内容做 EIP-712 签名，合约验签后写入记录。
 */
contract SubmissionRegistry is AccessControl, EIP712 {
    bytes32 public constant TEACHER_ROLE = keccak256("TEACHER_ROLE");
    bytes32 public constant STUDENT_ROLE = keccak256("STUDENT_ROLE");

    bytes32 private constant SUBMIT_TYPEHASH =
        keccak256(
            "SubmitRequest(uint256 assignmentId,bytes32 fileHash,string fileName,string uri,uint256 nonce,uint256 deadline)"
        );

    struct Assignment {
        uint256 id;
        string title;
        string course;
        uint64 deadline;
        uint64 createdAt;
        address creator;
        bool active;
    }

    struct Submission {
        uint256 id;
        uint256 assignmentId;
        address submitter;
        bytes32 fileHash;
        string fileName;
        string uri;
        uint64 timestamp;
        bool late;
        bool duplicate;
    }

    struct Batch {
        uint256 id;
        bytes32 root;
        uint32 count;
        uint64 timestamp;
        address anchor;
    }

    uint256 public assignmentCount;
    uint256 public duplicateCount;

    mapping(uint256 => Assignment) private _assignments;
    Submission[] private _submissions;
    Batch[] private _batches;

    mapping(uint256 => uint256[]) private _submissionIdsByAssignment;
    mapping(bytes32 => bool) public hashRecorded;
    mapping(bytes32 => uint256) public firstSubmissionIdByHash;
    mapping(address => uint256) public nonces;

    event AssignmentCreated(
        uint256 indexed id,
        string title,
        string course,
        uint64 deadline,
        address indexed creator
    );
    event AssignmentStatusChanged(uint256 indexed id, bool active);
    event Submitted(
        uint256 indexed id,
        uint256 indexed assignmentId,
        address indexed submitter,
        bytes32 fileHash,
        string fileName,
        string uri,
        uint64 timestamp,
        bool late,
        bool duplicate
    );
    event DuplicateDetected(
        bytes32 indexed fileHash,
        uint256 firstSubmissionId,
        uint256 indexed duplicateSubmissionId,
        address indexed submitter
    );
    event BatchAnchored(
        uint256 indexed batchId,
        bytes32 root,
        uint32 count,
        uint64 timestamp,
        address indexed anchor
    );
    event StudentAuthorized(address indexed student, bool allowed);

    constructor() EIP712("ChainProof", "1") {
        _grantRole(DEFAULT_ADMIN_ROLE, msg.sender);
        _grantRole(TEACHER_ROLE, msg.sender);
    }

    function createAssignment(
        string calldata title,
        string calldata course,
        uint64 deadline
    ) external onlyRole(TEACHER_ROLE) returns (uint256 id) {
        require(bytes(title).length > 0, "empty title");
        require(deadline == 0 || deadline > block.timestamp, "deadline in past");

        id = ++assignmentCount;
        _assignments[id] = Assignment({
            id: id,
            title: title,
            course: course,
            deadline: deadline,
            createdAt: uint64(block.timestamp),
            creator: msg.sender,
            active: true
        });

        emit AssignmentCreated(id, title, course, deadline, msg.sender);
    }

    function setAssignmentActive(uint256 assignmentId, bool active) external onlyRole(TEACHER_ROLE) {
        Assignment storage assignment = _assignments[assignmentId];
        require(assignment.id != 0, "assignment not found");
        assignment.active = active;
        emit AssignmentStatusChanged(assignmentId, active);
    }

    function grantStudent(address student) external onlyRole(TEACHER_ROLE) {
        require(student != address(0), "zero address");
        _grantRole(STUDENT_ROLE, student);
        emit StudentAuthorized(student, true);
    }

    function revokeStudent(address student) external onlyRole(TEACHER_ROLE) {
        _revokeRole(STUDENT_ROLE, student);
        emit StudentAuthorized(student, false);
    }

    function submit(
        uint256 assignmentId,
        bytes32 fileHash,
        string calldata fileName,
        string calldata uri,
        uint256 nonce,
        uint256 signatureDeadline,
        bytes calldata signature
    ) external returns (uint256 id) {
        require(hasRole(STUDENT_ROLE, msg.sender), "not authorized student");

        Assignment storage assignment = _assignments[assignmentId];
        require(assignment.id != 0, "assignment not found");
        require(assignment.active, "assignment closed");
        require(block.timestamp <= signatureDeadline, "signature expired");
        require(nonce == nonces[msg.sender], "invalid nonce");

        bytes32 structHash = keccak256(
            abi.encode(
                SUBMIT_TYPEHASH,
                assignmentId,
                fileHash,
                keccak256(bytes(fileName)),
                keccak256(bytes(uri)),
                nonce,
                signatureDeadline
            )
        );
        address signer = ECDSA.recover(_hashTypedDataV4(structHash), signature);
        require(signer == msg.sender, "invalid signature");

        nonces[msg.sender] = nonce + 1;

        bool isDuplicate = hashRecorded[fileHash];
        bool isLate = assignment.deadline != 0 && block.timestamp > assignment.deadline;

        id = _submissions.length + 1;
        _submissions.push(
            Submission({
                id: id,
                assignmentId: assignmentId,
                submitter: msg.sender,
                fileHash: fileHash,
                fileName: fileName,
                uri: uri,
                timestamp: uint64(block.timestamp),
                late: isLate,
                duplicate: isDuplicate
            })
        );
        _submissionIdsByAssignment[assignmentId].push(id);

        if (isDuplicate) {
            duplicateCount += 1;
            emit DuplicateDetected(
                fileHash,
                firstSubmissionIdByHash[fileHash],
                id,
                msg.sender
            );
        } else {
            hashRecorded[fileHash] = true;
            firstSubmissionIdByHash[fileHash] = id;
        }

        emit Submitted(
            id,
            assignmentId,
            msg.sender,
            fileHash,
            fileName,
            uri,
            uint64(block.timestamp),
            isLate,
            isDuplicate
        );
    }

    function anchorBatch(bytes32 root, uint32 count) external onlyRole(TEACHER_ROLE) returns (uint256 batchId) {
        require(root != bytes32(0), "empty root");
        require(count > 0, "empty batch");

        batchId = _batches.length + 1;
        _batches.push(
            Batch({
                id: batchId,
                root: root,
                count: count,
                timestamp: uint64(block.timestamp),
                anchor: msg.sender
            })
        );

        emit BatchAnchored(batchId, root, count, uint64(block.timestamp), msg.sender);
    }

    function verifyBatchProof(
        uint256 batchId,
        bytes32 leaf,
        bytes32[] calldata proof
    ) external view returns (bool) {
        if (batchId == 0 || batchId > _batches.length) return false;
        return MerkleProof.verify(proof, _batches[batchId - 1].root, leaf);
    }

    function getAssignments() external view returns (Assignment[] memory list) {
        list = new Assignment[](assignmentCount);
        for (uint256 i = 1; i <= assignmentCount; i++) {
            list[i - 1] = _assignments[i];
        }
    }

    function getAssignment(uint256 assignmentId) external view returns (Assignment memory) {
        return _assignments[assignmentId];
    }

    function getSubmissionCount() external view returns (uint256) {
        return _submissions.length;
    }

    function getSubmission(uint256 id) external view returns (Submission memory) {
        require(id > 0 && id <= _submissions.length, "submission not found");
        return _submissions[id - 1];
    }

    function getSubmissionsByAssignment(
        uint256 assignmentId
    ) external view returns (Submission[] memory list) {
        uint256[] storage ids = _submissionIdsByAssignment[assignmentId];
        list = new Submission[](ids.length);
        for (uint256 i = 0; i < ids.length; i++) {
            list[i] = _submissions[ids[i] - 1];
        }
    }

    function getAllSubmissions() external view returns (Submission[] memory) {
        return _submissions;
    }

    function getRecentSubmissions(uint256 limit) external view returns (Submission[] memory list) {
        uint256 total = _submissions.length;
        if (limit > total) limit = total;
        list = new Submission[](limit);
        for (uint256 i = 0; i < limit; i++) {
            list[i] = _submissions[total - limit + i];
        }
    }

    function getBatches() external view returns (Batch[] memory) {
        return _batches;
    }

    function getStats()
        external
        view
        returns (
            uint256 assignments,
            uint256 submissions,
            uint256 batches,
            uint256 duplicates
        )
    {
        return (assignmentCount, _submissions.length, _batches.length, duplicateCount);
    }

    function getFirstSubmissionByHash(
        bytes32 fileHash
    ) external view returns (Submission memory) {
        uint256 id = firstSubmissionIdByHash[fileHash];
        if (id == 0) {
            return Submission(0, 0, address(0), bytes32(0), "", "", 0, false, false);
        }
        return _submissions[id - 1];
    }
}
