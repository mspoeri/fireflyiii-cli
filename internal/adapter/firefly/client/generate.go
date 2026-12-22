//go:build generate

package client

//go:generate go tool -modfile=../../../../tools/go.mod github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen -config ../../../../api/firefly-iii/client.yaml ../../../../api/firefly-iii/v1.yaml
//go:generate go tool -modfile=../../../../tools/go.mod github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen -config ../../../../api/firefly-iii/operations.yaml ../../../../api/firefly-iii/v1.yaml
