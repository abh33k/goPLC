// Simple Hello World OPC UA Server in Go
//
// Uses github.com/awcullen/opcua (a well-documented, actively maintained
// native Go OPC UA server implementation). Mirrors the Python asyncua
// example: an object node "MyObject" containing a "HelloWorld" string and
// a "Counter" that increments once a second.
//
// IMPORTANT DIFFERENCE FROM THE PYTHON VERSION:
// This library requires a server certificate + private key, even for
// unencrypted testing — there's no "just start with no security" mode.
// This program generates a self-signed cert/key on first run under ./pki
// so you don't have to source one yourself.
//
// Setup:
//   go mod init opcua-hello-server
//   go get github.com/awcullen/opcua
//
// Run:
//   go run hello_opcua_server.go
//
// Connect with UaExpert (or any OPC UA client) to the endpoint printed on
// startup, e.g. opc.tcp://<hostname>:46010. Security policy will be "None".

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/awcullen/opcua/server"
	"github.com/awcullen/opcua/ua"
)

const (
	pkiDir   = "./pki"
	certFile = pkiDir + "/server.crt"
	keyFile  = pkiDir + "/server.key"
)

func main() {
	host, _ := os.Hostname()
	port := 46010
	endpointURL := fmt.Sprintf("opc.tcp://%s:%d", host, port)

	if err := ensurePKI(host); err != nil {
		log.Fatalf("failed to create PKI: %v", err)
	}

	// 1. Create the server
	srv, err := server.New(
		ua.ApplicationDescription{
			ApplicationURI:   fmt.Sprintf("urn:%s:hello-opcua-server", host),
			ProductURI:       "http://example.com/hello-opcua-server",
			ApplicationName:  ua.LocalizedText{Text: fmt.Sprintf("hello-opcua-server@%s", host), Locale: "en"},
			ApplicationType:  ua.ApplicationTypeServer,
			DiscoveryURLs:    []string{endpointURL},
		},
		certFile,
		keyFile,
		endpointURL,
		server.WithBuildInfo(ua.BuildInfo{
			ProductURI:       "http://example.com/hello-opcua-server",
			ManufacturerName: "example",
			ProductName:      "hello-opcua-server",
			SoftwareVersion:  "0.1.0",
		}),
		server.WithAnonymousIdentity(true),
		server.WithSecurityPolicyNone(true),
		server.WithInsecureSkipVerify(),
	)
	if err != nil {
		log.Fatalf("failed to create server: %v", err)
	}

	// 2. Register a custom namespace, like idx in the Python asyncua example
	nm := srv.NamespaceManager()
	nsIndex := nm.Add("http://example.com/hello-opcua-server/UA")

	objectsFolder, _ := nm.FindObject(ua.ParseNodeID("i=85")) // standard "Objects" folder (ns=0)

	// 3. Create "MyObject" under Objects
	myObjectID := ua.NewNodeIDString(nsIndex, "MyObject")
	myObject := server.NewObjectNode(
		srv, myObjectID,
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: "MyObject"},
		ua.LocalizedText{Text: "MyObject"},
		ua.LocalizedText{},
		nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDOrganizes, IsInverse: true, TargetID: ua.NewExpandedNodeID(objectsFolder.NodeID())},
		},
		0,
	)
	nm.AddNode(myObject)

	// 4. Add HelloWorld (string) and Counter (int32) variables under MyObject
	helloVar := server.NewVariableNode(
		srv, ua.NewNodeIDString(nsIndex, "HelloWorld"),
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: "HelloWorld"},
		ua.LocalizedText{Text: "HelloWorld"},
		ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDHasComponent, IsInverse: true, TargetID: ua.NewExpandedNodeID(myObjectID)},
		},
		ua.NewDataValue("Hello, World!", 0, time.Now(), 0, time.Now(), 0),
		ua.DataTypeIDString, -1, nil, byte(ua.AccessLevelsCurrentRead), 0, false, nil,
	)
	nm.AddNode(helloVar)

	counterVar := server.NewVariableNode(
		srv, ua.NewNodeIDString(nsIndex, "Counter"),
		ua.QualifiedName{NamespaceIndex: nsIndex, Name: "Counter"},
		ua.LocalizedText{Text: "Counter"},
		ua.LocalizedText{}, nil,
		[]ua.Reference{
			{ReferenceTypeID: ua.ReferenceTypeIDHasComponent, IsInverse: true, TargetID: ua.NewExpandedNodeID(myObjectID)},
		},
		ua.NewDataValue(int32(0), 0, time.Now(), 0, time.Now(), 0),
		ua.DataTypeIDInt32, -1, nil, byte(ua.AccessLevelsCurrentRead), 0, false, nil,
	)
	nm.AddNode(counterVar)

	// 5. Handle Ctrl-C for clean shutdown
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		<-sigCh
		log.Println("Stopping server...")
		srv.Close()
	}()

	// 6. Update the counter once a second
	go func() {
		var count int32
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			count++
			now := time.Now()
			counterVar.SetValue(ua.NewDataValue(count, 0, now, 0, now, 0))
			log.Printf("Counter updated to: %d", count)
		}
	}()

	// 7. Start the server (blocks until Close() is called)
	log.Printf("Starting server '%s' at '%s'\n", srv.LocalDescription().ApplicationName.Text, srv.EndpointURL())
	if err := srv.ListenAndServe(); err != nil && err != ua.BadServerHalted {
		log.Printf("server stopped: %v", err)
	}
}

// ensurePKI generates a self-signed certificate and key under ./pki if one
// doesn't already exist, so the server can run without external setup.
func ensurePKI(host string) error {
	if _, err := os.Stat(certFile); err == nil {
		if _, err := os.Stat(keyFile); err == nil {
			return nil // already present
		}
	}
	if err := os.MkdirAll(pkiDir, 0o755); err != nil {
		return err
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}

	template := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host, Organization: []string{"hello-opcua-server"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(5, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:     []string{host, "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return err
	}

	certOut, err := os.Create(filepath.Clean(certFile))
	if err != nil {
		return err
	}
	defer certOut.Close()
	pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes})

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	keyOut, err := os.OpenFile(filepath.Clean(keyFile), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer keyOut.Close()
	pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})

	return nil
}

var _ = context.Background // reserved for future context-aware handlers
