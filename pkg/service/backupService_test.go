// Copyright 2024-2025 NetCracker Technology Corporation
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	dto "github.com/Netcracker/qubership-dbaas-adapter-core/pkg/dao"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

const (
	testNamespace    = "dbaas-ci-target"
	testMicroservice = "dbaas-autotests-1"
	testOldDbName    = "dbaas_autotests_1_dbaas_ci_source_190247696211226"
	testDbMaxLength  = 48
)

// cassandraKeyspaceName is the set of names that Cassandra accepts for a keyspace.
var cassandraKeyspaceName = regexp.MustCompile(`^\w{1,48}$`)

// newBackupDaemonStub starts a backup daemon stub that saves the body of the last request.
func newBackupDaemonStub(t *testing.T, response string) (*httptest.Server, *[]byte) {
	t.Helper()
	var lastBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		lastBody = body
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	return server, &lastBody
}

func newTestBackupService(address string, specialSymbols []string) BackupAdministrationService {
	return DefaultBackupAdministrationService(zap.NewNop(), address, "user", "pass", false,
		nil, testDbMaxLength, specialSymbols)
}

func TestRestoreBackupV2ReplacesSpecialSymbols(t *testing.T) {
	server, lastBody := newBackupDaemonStub(t,
		`{"restoreId":"restore-1","status":"notStarted","creationTime":"2026-12-29T00:00:00Z"}`)
	backupService := newTestBackupService(server.URL, []string{"-"})

	restoreResponse, found := backupService.RestoreBackupV2(context.Background(), "backup-1",
		dto.CreateRestoreRequest{
			StorageName: "s3",
			BlobPath:    "path",
			Databases: []dto.RestoreMapping{{
				MicroserviceName: testMicroservice,
				DatabaseName:     testOldDbName,
				Namespace:        testNamespace,
			}},
		}, false)
	require.True(t, found)

	var daemonRequest dto.RestoreRequestV2
	require.NoError(t, json.Unmarshal(*lastBody, &daemonRequest))
	require.Len(t, daemonRequest.Databases, 1)
	newDbName := daemonRequest.Databases[0].DatabaseName
	assert.Equal(t, testOldDbName, daemonRequest.Databases[0].PreviousDatabaseName)
	assert.Regexp(t, cassandraKeyspaceName, newDbName)

	require.Len(t, restoreResponse.Databases, 1)
	assert.Equal(t, newDbName, restoreResponse.Databases[0].DatabaseName)
	assert.Equal(t, testOldDbName, *restoreResponse.Databases[0].PreviousDatabaseName)
}

func TestRestoreBackupV2KeepsNameWithoutSpecialSymbols(t *testing.T) {
	server, lastBody := newBackupDaemonStub(t,
		`{"restoreId":"restore-1","status":"notStarted","creationTime":"2026-12-29T00:00:00Z"}`)
	backupService := newTestBackupService(server.URL, nil)

	_, found := backupService.RestoreBackupV2(context.Background(), "backup-1",
		dto.CreateRestoreRequest{
			StorageName: "s3",
			BlobPath:    "path",
			Databases: []dto.RestoreMapping{{
				MicroserviceName: testMicroservice,
				DatabaseName:     testOldDbName,
				Namespace:        testNamespace,
			}},
		}, false)
	require.True(t, found)

	var daemonRequest dto.RestoreRequestV2
	require.NoError(t, json.Unmarshal(*lastBody, &daemonRequest))
	require.Len(t, daemonRequest.Databases, 1)
	assert.True(t, strings.Contains(daemonRequest.Databases[0].DatabaseName, "-"),
		"an adapter without special symbols must get the name unchanged, got %q",
		daemonRequest.Databases[0].DatabaseName)
}

func TestRestoreBackupReplacesSpecialSymbols(t *testing.T) {
	server, lastBody := newBackupDaemonStub(t, `"task-1"`)
	backupService := newTestBackupService(server.URL, []string{"-"})

	_, err := backupService.RestoreBackup(context.Background(), "backup-1",
		[]dto.DbInfo{{Name: testOldDbName, Namespace: testNamespace, Microservice: testMicroservice}},
		true, false)
	require.NoError(t, err)

	var daemonRequest dto.RestoreRequest
	require.NoError(t, json.Unmarshal(*lastBody, &daemonRequest))
	require.Contains(t, daemonRequest.ChangeDbNames, testOldDbName)
	assert.Regexp(t, cassandraKeyspaceName, daemonRequest.ChangeDbNames[testOldDbName])
}
