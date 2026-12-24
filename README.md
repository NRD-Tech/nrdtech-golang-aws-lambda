# Golang AWS Lambda App

Template for a Go Lambda triggered by **EventBridge schedule**, **SQS**, or **API Gateway**. One trigger is active at a time via `trigger_type` in config; no Terraform files are commented out.

## Quick Start

- **Run tests:** `go test -v ./...`
- **Build:** `go build -v ./cmd/lambda`
- **Configure:** `python3 setup.py`
- **Deploy:** see [GitHub Actions](#github-actions-github-flow), or run `ENVIRONMENT=staging ./deploy.sh` locally.

## Technology Stack

- Go 1.27.5
- Docker
- Terraform (single main stack; state in S3)
- Tags + AWS Resource Groups for cost/resource grouping

---

# Configuring the App for AWS Deployment

## OIDC Pre-Requisite

- An AWS role for OIDC and an S3 bucket for Terraform state must exist (e.g. via [nrdtech-terraform-aws-account-bootstrap](https://github.com/NRD-Tech/nrdtech-terraform-aws-account-bootstrap)).
- You need: **AWS Role ARN** and **Terraform state bucket name**.

## Configure Settings

1. **Edit `config.global`** — set at least:
   - `APP_IDENT_WITHOUT_ENV`
   - `TERRAFORM_STATE_BUCKET`
   - `AWS_DEFAULT_REGION`
   - `AWS_ROLE_ARN`

2. **Set `trigger_type`** in `config.global` (or override in `config.staging` / `config.prod`):
   - `trigger_type=sqs` — SQS queue (default)
   - `trigger_type=api_gateway` — API Gateway HTTP API
   - `trigger_type=eventbridge` — EventBridge Scheduler (cron/rate)

   All three Terraform trigger files stay in the repo; only the one matching `trigger_type` is applied. To switch triggers, change this value and re-deploy (no uncommenting or manual state fixes).

3. **Ensure `cmd/lambda/main.go` matches your trigger** — use the corresponding template as your entrypoint:
   - **SQS:** `main_sqs_trigger.go.tmpl` → build as `main.go`
   - **API Gateway:** `main_api_gateway.go.tmpl` → build as `main.go`
   - **EventBridge:** `main_event_bridge.go.tmpl` → build as `main.go`

4. **If using API Gateway:** set `API_DOMAIN` and `API_ROOT_DOMAIN` in `config.staging` and `config.prod` (optional; only needed for custom domain). `API_ROOT_DOMAIN` must exist in Route53.

5. **If using EventBridge:** adjust `schedule_expression` in `terraform/main/lambda_eventbridge_schedule.tf` if needed (cron or rate).

6. **Edit `go.mod`** — set the module name (e.g. same as `APP_IDENT_WITHOUT_ENV`).

## GitHub Actions (GitHub Flow)

`setup.py --enable-github-workflow` turns the workflow on (or rename `.github/workflows/github_flow.yml.disabled` to `github_flow.yml`). It reads the role and region from `config.global`.

| Event | What runs |
|-------|-----------|
| Pull request to `main` | Tests, Terraform scan, and a staging plan posted as a PR comment |
| Push to `main` | Tests, Terraform scan, and a staging plan |
| Publish a GitHub release (`./create-release.sh`) | Tests and a production plan |
| Actions → Run workflow | Deploys or destroys the environment you pick |
| Push a tag `destroy-staging-*` / `destroy-prod-*` | Destroys that environment |
| Every Monday | Drift check on staging and production |

`GITHUB_APPROVAL_MODE` in `config.global` decides how plans get applied:

- `dispatch` (default): a push or release only plans. To apply, use **Actions → Run workflow**. Production only runs from `main` or a `v*` tag.
- `environment`: a push or release also applies, after approval on the `staging` / `production` GitHub Environment. **Add required reviewers to both environments first.** Without them GitHub does not pause, and the apply runs straight away.

Destroy tags also go through those environments, so without required reviewers anyone who can push a tag can destroy production.

---

# Setting Up Your Development Environment

## Clone and clean the template (GitHub)

- Use “Use this template” on [NRD-Tech/nrdtech-golang-aws-lambda](https://github.com/NRD-Tech/nrdtech-golang-aws-lambda) to create a new repository, then clone it.
- For proprietary use: [Proprietary licensing](#how-to-use-this-template-for-a-proprietary-project).

## Clone and clean the template (without GitHub)

```bash
git clone https://github.com/NRD-Tech/nrdtech-golang-aws-lambda.git my-project
cd my-project
rm -fR .git .idea
git init
git add .
git commit -m 'init'
```

---

# Deploy and destroy from your machine

- **Staging:** `ENVIRONMENT=staging ./deploy.sh`
- **Production:** `ENVIRONMENT=prod ./deploy.sh`
- **Destroy:** add `-d`, e.g. `ENVIRONMENT=staging ./deploy.sh -d`

---

# Misc How-To's

## How to use this template for a proprietary project

This project's license (MIT License) allows you to create proprietary code based on this template. Replace the LICENSE file with your terms and optionally add a NOTICE file stating that the original work is licensed under the MIT License.

## Run the Lambda Docker image locally

```bash
aws ecr get-login-password --region us-west-2 | \
  docker login --username AWS --password-stdin <account>.dkr.ecr.<region>.amazonaws.com

docker run --rm -p 9000:8080 -it <account>.dkr.ecr.<region>.amazonaws.com/<repository>:latest

curl -XPOST "http://localhost:9000/2015-03-31/functions/function/invocations" -d '{}'
```

## Inspect the Docker image (dive)

```bash
alias dive="docker run -ti --rm -v /var/run/docker.sock:/var/run/docker.sock wagoodman/dive"
dive <account>.dkr.ecr.<region>.amazonaws.com/<repository>:latest
```

## View image architecture

```bash
export AWS_PROFILE=yourprofile
aws ecr get-login-password --region us-west-2 | \
  docker login --username AWS --password-stdin <account>.dkr.ecr.<region>.amazonaws.com
docker pull <account>.dkr.ecr.<region>.amazonaws.com/<repository>:latest
docker inspect <account>.dkr.ecr.<region>.amazonaws.com/<repository>:latest
```

## Security defaults

- **Public API:** the `api_gateway` trigger is open to the internet and has no authentication. Add an authorizer in `terraform/main/lambda_api_gateway.tf` or check callers in the app.
- **AWS access:** the function can write its own logs and publish CloudWatch metrics. Add any other permission it needs in `terraform/main/lambda.tf`.
- **SQS:** a failed message is retried on its own, without repeating the rest of the batch, then moves to the dead-letter queue, which keeps it for 14 days.
- **Images:** base images are pinned to a version, and the Docker build token for private packages is passed as a BuildKit secret, so it never lands in an image layer or a Terraform plan.
- **Logs:** CloudWatch logs are kept for `LOG_RETENTION_DAYS` (default 90).
- **Providers:** `terraform/main/.terraform.lock.hcl` is committed so every machine uses the same provider builds. After changing a version constraint, refresh it with:

  ```bash
  cd terraform/main && terraform init -backend=false -upgrade && terraform providers lock -platform=linux_amd64 -platform=linux_arm64 -platform=darwin_amd64 -platform=darwin_arm64 -platform=windows_amd64
  ```

## Encryption defaults

- **API Gateway:** the API and its custom domain are Regional and use `SecurityPolicy_TLS13_1_2_PQ_2025_09`: TLS 1.3 and 1.2, plus hybrid post-quantum key exchange for clients that offer it. API Gateway offers this on Regional endpoints only, so the certificate is created in the API's own region. The endpoint access mode starts at `BASIC`; AWS recommends moving to `STRICT` once traffic is checked.
- **Outbound calls:** Go 1.24 and later offer post-quantum key exchange (X25519MLKEM768) by default. Keep the `go` line in `go.mod` at 1.24 or higher and do not set `CurvePreferences`.
- **At rest:** the ECR repository and the SQS queues are encrypted with AES-256, set explicitly in Terraform. Images are scanned on push.
- These API Gateway settings need the AWS Terraform provider 6.x.
