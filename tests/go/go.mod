// A module of its own, deliberately separate from scripts/contractor.
//
// scripts/contractor has zero external dependencies, and that is load-bearing:
// it is why the Validate lane needs no go.sum cache, why Trivy's gomod scan
// of the shipped binary has nothing to find, and why Dependabot never opens a
// pull request against the one program that can destroy infrastructure.
// Terratest pulls in the Kubernetes client set and most of its transitive
// world; putting that in ignite's module would trade all of the above for
// test-only code that never ships.
//
// THE PROTECTION RUNS ONE WAY. The contractor must never depend on this module;
// this module depending on the contractor costs the contractor nothing, because
// a requirement is recorded in the requirer's go.mod, not the required one's.
// So the tiers here import the contractor's public packages - config and
// repopath - through the local replace below, and read the rendered config with
// the same reader the program uses.
//
// That used to be impossible. Everything shared lived under internal/, which
// Go refuses to let another module import, so the harness kept its own copy of
// the config types and defended it as an independent reader. It caught no
// misreading. When the config shape changed, the program's reader was updated
// and the copy was not; Go filled the missing fields with empty strings, and
// the nightly handed object storage an empty bucket name and empty
// credentials. The copy produced the misreading it was kept to catch.
module homelab/tests

go 1.26.10

require (
	github.com/gruntwork-io/terratest v1.0.1
	github.com/hashicorp/hcl/v2 v2.26.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/stretchr/testify v1.12.1
	github.com/yuin/goldmark/v2 v2.2.0
	github.com/zclconf/go-cty v1.20.0
	golang.org/x/mod v0.44.0
	gopkg.in/yaml.v3 v3.0.1
	homelab/contractor v0.0.0-00010101000000-000000000000
	homelab/details v0.0.0
	homelab/superintendent v0.0.0
	k8s.io/api v0.37.4
	k8s.io/apimachinery v0.37.4
	mvdan.cc/sh/v3 v3.15.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/agext/levenshtein v1.2.3 // indirect
	github.com/apparentlymart/go-textseg/v15 v15.0.0 // indirect
	github.com/apparentlymart/go-textseg/v17 v17.0.1 // indirect
	github.com/aws/aws-sdk-go-v2 v1.50.0 // indirect
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.7.31 // indirect
	github.com/aws/aws-sdk-go-v2/config v1.34.0 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.22.0 // indirect
	github.com/aws/aws-sdk-go-v2/feature/ec2/imds v1.20.14 // indirect
	github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager v0.6.7 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.17 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.17 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.17 // indirect
	github.com/aws/aws-sdk-go-v2/service/acm v1.55.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/autoscaling v1.84.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs v1.94.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/dynamodb v1.76.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ec2 v1.355.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ecr v1.72.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ecrpublic v1.50.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ecs v1.108.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/iam v1.72.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.29 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/checksum v1.11.18 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/endpoint-discovery v1.13.17 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.17 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/s3shared v1.20.17 // indirect
	github.com/aws/aws-sdk-go-v2/service/kms v1.65.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/lambda v1.121.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/rds v1.138.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/route53 v1.75.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/s3 v1.119.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/secretsmanager v1.53.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/signin v1.16.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/sns v1.50.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/sqs v1.55.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ssm v1.86.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/sso v1.41.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/ssooidc v1.46.0 // indirect
	github.com/aws/aws-sdk-go-v2/service/sts v1.57.0 // indirect
	github.com/aws/smithy-go v1.31.0 // indirect
	github.com/bgentry/go-netrc v0.0.0-20140422174119-9fd32a8b3d3d // indirect
	github.com/boombuler/barcode v1.1.1 // indirect
	github.com/cpuguy83/go-md2man/v2 v2.0.7 // indirect
	github.com/davecgh/go-spew v1.1.2-0.20180830191138-d8f796af33cc // indirect
	github.com/emicklei/go-restful/v3 v3.14.0 // indirect
	github.com/fxamacker/cbor/v2 v2.10.0 // indirect
	github.com/go-errors/errors v1.5.1 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-openapi/core/json v0.0.5 // indirect
	github.com/go-openapi/go-yaml v0.0.6 // indirect
	github.com/go-openapi/jsonpointer v1.0.4 // indirect
	github.com/go-openapi/jsonreference v1.0.4 // indirect
	github.com/go-openapi/swag v0.30.1 // indirect
	github.com/go-openapi/swag/cmdutils v0.30.1 // indirect
	github.com/go-openapi/swag/conv v0.30.1 // indirect
	github.com/go-openapi/swag/fileutils v0.30.1 // indirect
	github.com/go-openapi/swag/jsonutils v0.30.1 // indirect
	github.com/go-openapi/swag/loading v0.30.1 // indirect
	github.com/go-openapi/swag/mangling v0.30.1 // indirect
	github.com/go-openapi/swag/netutils v0.30.1 // indirect
	github.com/go-openapi/swag/pools v0.30.1 // indirect
	github.com/go-openapi/swag/stringutils v0.30.1 // indirect
	github.com/go-openapi/swag/typeutils v0.30.1 // indirect
	github.com/go-openapi/swag/yamlutils v0.30.1 // indirect
	github.com/go-sql-driver/mysql v1.11.0 // indirect
	github.com/google/gnostic-models v0.7.3 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.4-0.20250319132907-e064f32e3674 // indirect
	github.com/gruntwork-io/go-commons v0.17.2 // indirect
	github.com/hashicorp/errwrap v1.1.0 // indirect
	github.com/hashicorp/go-cleanhttp v0.5.2 // indirect
	github.com/hashicorp/go-getter/v2 v2.2.6 // indirect
	github.com/hashicorp/go-multierror v1.1.1 // indirect
	github.com/hashicorp/go-safetemp v1.0.0 // indirect
	github.com/hashicorp/go-version v1.9.0 // indirect
	github.com/hashicorp/terraform-json v0.29.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.4 // indirect
	github.com/jinzhu/copier v0.4.0 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/mattn/go-zglob v0.0.9 // indirect
	github.com/mitchellh/go-homedir v1.1.0 // indirect
	github.com/mitchellh/go-testing-interface v1.14.1 // indirect
	github.com/mitchellh/go-wordwrap v1.0.1 // indirect
	github.com/moby/spdystream v0.5.1 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.3-0.20250322232337-35a7c28c31ee // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/pquerna/otp v1.5.0 // indirect
	github.com/russross/blackfriday/v2 v2.1.0 // indirect
	github.com/spf13/pflag v1.1.0 // indirect
	github.com/tmccombs/hcl2json v0.6.9 // indirect
	github.com/ulikunitz/xz v0.5.18 // indirect
	github.com/urfave/cli/v2 v2.27.7 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	github.com/xrash/smetrics v0.0.0-20240521201337-686a1a2994c1 // indirect
	go.yaml.in/yaml/v2 v2.4.5 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/term v0.49.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
	google.golang.org/protobuf v1.37.0-rc.1 // indirect
	gopkg.in/evanphx/json-patch.v4 v4.13.0 // indirect
	gopkg.in/inf.v0 v0.9.1 // indirect
	k8s.io/client-go v0.37.4 // indirect
	k8s.io/klog/v2 v2.140.0 // indirect
	k8s.io/kube-openapi v0.0.0-20260721132016-d427ff9ee9ad // indirect
	k8s.io/streaming v0.38.0 // indirect
	k8s.io/utils v0.0.0-20260626114624-be93311217bd // indirect
	sigs.k8s.io/json v0.0.0-20250730193827-2d320260d730 // indirect
	sigs.k8s.io/randfill v1.0.0 // indirect
	sigs.k8s.io/structured-merge-diff/v6 v6.4.2 // indirect
	sigs.k8s.io/yaml v1.6.0 // indirect
)

// The contractor, from this checkout. Never a published version: there is
// none, and the point is to read the config with the code in this tree.
replace homelab/contractor => ../../scripts/contractor

// Standard details, from this checkout, for the same reason as the contractor.
replace homelab/details => ../../scripts/details

// What the superintendent asks before it merges, for the script it runs.
replace homelab/superintendent => ../../scripts/superintendent
