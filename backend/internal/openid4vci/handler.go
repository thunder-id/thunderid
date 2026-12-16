// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// Route paths for the OpenID4VCI issuer endpoints.
const (
	metadataPath        = "/.well-known/openid-credential-issuer"
	offerPath           = "/openid4vci/offer"
	credentialOfferPath = "/openid4vci/credential-offer" //nolint:gosec
	noncePath           = "/openid4vci/nonce"
	credentialPath      = "/openid4vci/credential" //nolint:gosec
	// preAuthorizedOfferPath is the API an issuer backend calls to create a pre-authorized credential offer.
	preAuthorizedOfferPath = "/openid4vci/pre-authorized-offers"
)

// offerConfigParam is the query parameter naming the credential configuration to offer.
const offerConfigParam = "credential_configuration_id"

// authSchemes are the Authorization header schemes the credential endpoint accepts.
// DPoP-bound access tokens (RFC 9449) are presented with the "DPoP" scheme.
var authSchemes = []string{"Bearer ", "DPoP "}

// maxCredentialRequestBytes bounds the credential request body size.
const maxCredentialRequestBytes = 1 << 20

// openID4VCIHandler serves the OpenID4VCI issuer endpoints.
type openID4VCIHandler struct {
	service            OpenID4VCIServiceInterface
	dpopVerifier       dpop.VerifierInterface
	credentialEndpoint string
	nonceTTL           time.Duration
}

func newOpenID4VCIHandler(
	svc OpenID4VCIServiceInterface, dpopVerifier dpop.VerifierInterface,
	credentialEndpoint string, nonceTTL time.Duration,
) *openID4VCIHandler {
	return &openID4VCIHandler{
		service:            svc,
		dpopVerifier:       dpopVerifier,
		credentialEndpoint: credentialEndpoint,
		nonceTTL:           nonceTTL,
	}
}

// HandleMetadata returns the credential issuer metadata document: as JSON, or as a signed JWT for a wallet
// whose Accept header asks for application/jwt (OpenID4VCI 1.0 section 12.2.2).
func (h *openID4VCIHandler) HandleMetadata(w http.ResponseWriter, r *http.Request) {
	if acceptsMediaType(r.Header.Get("Accept"), jwtMediaType) {
		token, err := h.service.SignedMetadata(r.Context())
		if err != nil {
			log.GetLogger().Error(r.Context(), "Failed to sign the credential issuer metadata", log.Error(err))
			writeOID4VCIError(w, oid4vciError{Status: http.StatusInternalServerError, Code: errCodeServerError})
			return
		}
		w.Header().Set("Content-Type", jwtMediaType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(token)) //nolint:gosec // a JWT this issuer signed, served as application/jwt
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, h.service.GetMetadata(r.Context()))
}

// HandleOffer returns an issuer-initiated credential offer and its
// openid-credential-offer:// deep link for the requested credential configuration.
func (h *openID4VCIHandler) HandleOffer(w http.ResponseWriter, r *http.Request) {
	configID := sysutils.SanitizeString(r.URL.Query().Get(offerConfigParam))
	if configID == "" {
		writeOID4VCIError(w, toOID4VCIError(ErrInvalidRequest))
		return
	}
	offer, deepLink, err := h.service.GenerateCredentialOffer(r.Context(), configID)
	if err != nil {
		writeOID4VCIError(w, toOID4VCIError(err))
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, map[string]interface{}{
		"credential_offer":     offer,
		"credential_offer_uri": deepLink,
	})
}

// HandleCredentialOffer returns a stored credential offer by id (the target of
// credential_offer_uri).
func (h *openID4VCIHandler) HandleCredentialOffer(w http.ResponseWriter, r *http.Request) {
	id := sysutils.SanitizeString(r.PathValue("id"))
	if id == "" {
		writeOID4VCIError(w, toOID4VCIError(ErrInvalidRequest))
		return
	}
	offer, err := h.service.GetCredentialOffer(r.Context(), id)
	if err != nil {
		writeOID4VCIError(w, toOID4VCIError(err))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, offer)
}

// HandleNonce issues a fresh c_nonce for holder proofs.
func (h *openID4VCIHandler) HandleNonce(w http.ResponseWriter, r *http.Request) {
	nonce, err := h.service.GenerateNonce(r.Context())
	if err != nil {
		log.GetLogger().Error(r.Context(), "Failed to issue c_nonce", log.Error(err))
		writeOID4VCIError(w, oid4vciError{
			Status: http.StatusInternalServerError, Code: errCodeServerError,
			Description: "Failed to issue c_nonce",
		})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, NonceResponse{CNonce: nonce})
}

// HandleCredential issues an SD-JWT VC for the bearer-authorized subject.
func (h *openID4VCIHandler) HandleCredential(w http.ResponseWriter, r *http.Request) {
	// Reject access tokens presented in the query string (RFC 6750 §2).
	if r.URL.Query().Has("access_token") {
		writeOID4VCIError(w, toOID4VCIError(ErrInvalidToken))
		return
	}
	token := bearerToken(r)
	if token == "" {
		writeOID4VCIError(w, toOID4VCIError(ErrInvalidToken))
		return
	}
	if err := h.verifyDPoP(r, token); err != nil {
		e := toOID4VCIError(err)
		if e.Code == errCodeUseDPoPNonce {
			nonce, nonceErr := h.dpopVerifier.IssueNonce(r.Context())
			if nonceErr != nil {
				log.GetLogger().Error(r.Context(), "Failed to issue a DPoP nonce", log.Error(nonceErr))
				e = toOID4VCIError(nonceErr)
			}
			e.DPoPNonce = nonce
		}
		writeOID4VCIError(w, e)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxCredentialRequestBytes))
	if err != nil {
		writeOID4VCIError(w, toOID4VCIError(ErrInvalidRequest))
		return
	}

	// An encrypted request is opened first, and its response sealed to the key the wallet asked for.
	body, sealTo, err := h.service.OpenCredentialRequest(r.Context(), body, r.Header.Get("Content-Type"))
	if err != nil {
		writeOID4VCIError(w, toOID4VCIError(err))
		return
	}

	resp, err := h.service.IssueCredential(r.Context(), token, body)
	if err != nil {
		e := toOID4VCIError(err)
		if e.Code == errCodeInvalidProof || e.Code == errCodeInvalidNonce {
			if nonce, nonceErr := h.service.GenerateNonce(r.Context()); nonceErr == nil {
				e.CNonce = nonce
				e.CNonceExpiresIn = int64(h.nonceTTL.Seconds())
			}
		}
		writeOID4VCIError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if sealTo != nil {
		sealed, err := h.service.SealCredentialResponse(r.Context(), resp, sealTo)
		if err != nil {
			log.GetLogger().Error(r.Context(), "Failed to encrypt the credential response", log.Error(err))
			writeOID4VCIError(w, toOID4VCIError(err))
			return
		}
		w.Header().Set("Content-Type", jwtMediaType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sealed)) //nolint:gosec // a JWE of the credential response, served as application/jwt
		return
	}
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusOK, resp)
}

// bearerToken extracts the access token from the Authorization header, accepting
// both the Bearer and DPoP schemes.
func bearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	for _, scheme := range authSchemes {
		if len(auth) > len(scheme) && strings.EqualFold(auth[:len(scheme)], scheme) {
			return strings.TrimSpace(auth[len(scheme):])
		}
	}
	return ""
}

// verifyDPoP enforces the DPoP proof (RFC 9449 §7) when the access token is
// sender-constrained via cnf.jkt. Bearer (unbound) tokens are left untouched here: the service
// refuses them for a credential that follows HAIP 1.0 (section 4), which its conformance profile decides.
func (h *openID4VCIHandler) verifyDPoP(r *http.Request, token string) error {
	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return ErrInvalidToken
	}
	cnfJkt, err := dpop.ExtractCnfJkt(claims)
	if err != nil {
		return ErrInvalidToken
	}
	if cnfJkt == "" {
		return nil
	}
	proof := r.Header.Get("DPoP")
	if h.dpopVerifier == nil || proof == "" {
		return ErrInvalidDPoP
	}
	if _, err := h.dpopVerifier.Verify(r.Context(), dpop.VerifyParams{
		Proof:       proof,
		HTM:         r.Method,
		HTU:         h.credentialEndpoint,
		AccessToken: token,
		ExpectedJkt: cnfJkt,
		// writeOID4VCIError answers a nonce challenge with the DPoP-Nonce header.
		RequireNonce: true,
	}); err != nil {
		if errors.Is(err, dpop.ErrUseNonce) {
			return ErrUseDPoPNonce
		}
		return ErrInvalidDPoP
	}
	return nil
}

// writeOID4VCIError writes the OpenID4VCI error body, adding WWW-Authenticate on 401.
func writeOID4VCIError(w http.ResponseWriter, e oid4vciError) {
	if e.Status == http.StatusUnauthorized {
		scheme := "Bearer"
		if e.Code == errCodeInvalidDPoPProof || e.Code == errCodeUseDPoPNonce {
			scheme = "DPoP"
		}
		w.Header().Set("WWW-Authenticate",
			scheme+` error="`+e.Code+`", error_description="`+e.Description+`"`)
	}
	if e.DPoPNonce != "" {
		w.Header().Set("DPoP-Nonce", e.DPoPNonce)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(e)
}

// HandleCreatePreAuthorizedOffer creates a pre-authorized credential offer for a user the caller identified.
func (h *openID4VCIHandler) HandleCreatePreAuthorizedOffer(w http.ResponseWriter, r *http.Request) {
	var req PreAuthorizedOfferRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPreAuthorizedOfferRequestBytes))
	if err != nil || json.Unmarshal(body, &req) != nil {
		writeOID4VCIError(w, oid4vciError{Status: http.StatusBadRequest, Code: errCodeInvalidRequest,
			Description: "The request body is not a valid JSON offer request"})
		return
	}
	resp, err := h.service.CreatePreAuthorizedOffer(r.Context(), req)
	if err != nil {
		writeOID4VCIError(w, toPreAuthorizedOfferError(r.Context(), err))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	sysutils.WriteSuccessResponse(r.Context(), w, http.StatusCreated, resp)
}
