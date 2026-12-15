package handler

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"

	"chainproof/backend/internal/handover"
	"chainproof/backend/internal/model"
)

func TestHandoverHTTPFlow(t *testing.T) {
	server, db, _ := newTestServer(t, "")
	account := func() (*ecdsa.PrivateKey, common.Address, string) {
		t.Helper()
		key, err := crypto.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		address := crypto.PubkeyToAddress(key.PublicKey)
		user := model.User{WalletAddress: address.Hex(), Role: "student", Status: "active"}
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
		token, err := server.jwt.Issue(user)
		if err != nil {
			t.Fatal(err)
		}
		return key, address, token
	}
	senderKey, sender, senderToken := account()
	receiverKey, receiver, receiverToken := account()
	_, anchor, anchorToken := account()
	_, _, outsiderToken := account()
	domain := handover.Domain{Name: "ChainProof Handover", Version: "1", ChainID: "31337", VerifyingContract: common.HexToAddress("0x1234")}
	txHash := common.HexToHash("0x7777")
	var rpcReady bool
	server.handover = &handoverAPI{
		domain: domain, sender: sender, receiver: receiver,
		deployment: handover.Deployment{Anchor: anchor, GenesisHash: common.HexToHash("0x5678"), DeploymentBlock: 1},
		confirm: func(_ context.Context, id uint64, root common.Hash, count uint32, tx common.Hash) (handover.AnchorEvidence, error) {
			if !rpcReady || id != 1 || root == (common.Hash{}) || count != 2 || tx != txHash {
				return handover.AnchorEvidence{}, errors.New("RPC unavailable or wrong commitment")
			}
			return handover.AnchorEvidence{TxHash: tx, BlockHash: common.HexToHash("0x9876"), BlockNumber: "2", Anchor: anchor}, nil
		},
	}

	const base = "/api/v1/handover"
	jsonRequest := func(method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		response := performJSON(t, server.Router(), method, base+path, body, token)
		if response.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, response.Code, want, response.Body)
		}
		return response
	}
	const firstPDF = "%PDF-1.4\noriginal\n%%EOF"
	const secondPDF = "%PDF-1.4\nrevised\n%%EOF"
	upload := func(pdf, workID, token string, status int) handoverVersionView {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		_ = form.WriteField("title", "课题论文")
		_ = form.WriteField("changeNote", "修订说明")
		_ = form.WriteField("workId", workID)
		part, err := form.CreateFormFile("file", "paper.pdf")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(pdf))
		_ = form.Close()
		request := httptest.NewRequest("POST", base+"/versions", &body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		request.Header.Set("Authorization", "Bearer "+token)
		response := httptest.NewRecorder()
		server.Router().ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("upload: got %d want %d: %s", response.Code, status, response.Body)
		}
		var result handoverVersionView
		if status == 201 {
			if err := json.Unmarshal(decodeEnvelope(t, response).Data, &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	signature := func(digest common.Hash, key *ecdsa.PrivateKey) map[string]string {
		t.Helper()
		sig, err := crypto.Sign(digest[:], key)
		if err != nil {
			t.Fatal(err)
		}
		sig[64] += 27
		return map[string]string{"signature": hexutil.Encode(sig)}
	}
	jsonRequest("GET", "", outsiderToken, nil, 403)
	upload("not a PDF", "", senderToken, 400)
	v1 := upload(firstPDF, "", senderToken, 201)
	v1Path := "/versions/" + strconv.FormatUint(v1.ID, 10)
	jsonRequest("GET", v1Path+"/file", receiverToken, nil, 403)
	upload(secondPDF, v1.Delivery.WorkID.Hex(), senderToken, 409)
	digest, err := handover.DeliveryDigest(domain, v1.Delivery)
	if err != nil {
		t.Fatal(err)
	}
	jsonRequest("POST", v1Path+"/delivery", senderToken, signature(digest, receiverKey), 400)
	jsonRequest("POST", v1Path+"/delivery", senderToken, signature(digest, senderKey), 200)
	jsonRequest("POST", v1Path+"/delivery", senderToken, signature(digest, senderKey), 200)
	jsonRequest("POST", v1Path+"/receipt", receiverToken, signature(digest, receiverKey), 409)
	jsonRequest("GET", v1Path+"/credential", senderToken, nil, 409)
	if response := jsonRequest("GET", v1Path+"/file", receiverToken, nil, 200); response.Body.String() != firstPDF {
		t.Fatal("wrong PDF")
	}
	v2 := upload(secondPDF, v1.Delivery.WorkID.Hex(), senderToken, 201)
	v2Path := "/versions/" + strconv.FormatUint(v2.ID, 10)
	digest, err = handover.DeliveryDigest(domain, v2.Delivery)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := handover.ReceiptDigest(domain, digest)
	if err != nil {
		t.Fatal(err)
	}
	jsonRequest("POST", v2Path+"/receipt", receiverToken, signature(receipt, receiverKey), 409)
	jsonRequest("POST", v2Path+"/delivery", senderToken, signature(digest, senderKey), 200)
	jsonRequest("POST", v2Path+"/receipt", senderToken, signature(receipt, receiverKey), 403)
	jsonRequest("POST", v2Path+"/receipt", receiverToken, signature(receipt, receiverKey), 200)
	ids := map[string]any{"versionIds": []uint64{v1.ID, v2.ID}}
	jsonRequest("POST", "/batches", anchorToken, ids, 200)
	jsonRequest("POST", "/batches", anchorToken, ids, 200)
	payload := map[string]string{"txHash": txHash.Hex()}
	jsonRequest("POST", "/batches/1/confirm", anchorToken, payload, 503)
	jsonRequest("GET", v2Path+"/credential", receiverToken, nil, 409)
	rpcReady = true
	jsonRequest("POST", "/batches/1/confirm", anchorToken, payload, 200)
	jsonRequest("POST", "/batches/1/confirm", anchorToken, payload, 200)
	response := jsonRequest("GET", v2Path+"/credential", receiverToken, nil, 200)
	var credential struct {
		SchemaVersion int
		Proof         []common.Hash
		TxHash        common.Hash
	}
	if err := json.Unmarshal(response.Body.Bytes(), &credential); err != nil {
		t.Fatal(err)
	}
	if credential.SchemaVersion != 1 || len(credential.Proof) != 1 || credential.TxHash != txHash {
		t.Fatal("incomplete export")
	}
}
