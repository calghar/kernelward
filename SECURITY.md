<!-- markdownlint-disable MD040-->
# Security Policy

## Supported Versions

Security patches are released for supported versions based on severity.

| Version | Supported          |
| ------- | ------------------ |
| 1.0.x   | :white_check_mark: |
| < 1.0   | :x:                |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues.**

Report security vulnerabilities by email to: **<farooqshaikh36@gmail.com>**

### What to Include

- **Description**: Clear description of the vulnerability
- **Impact**: What an attacker could achieve
- **Reproduction**: Step-by-step instructions to reproduce
- **Proof of Concept**: Minimal PoC if possible
- **Environment**: Affected versions, OS, configurations
- **Mitigation**: Any workarounds you've identified

### Response Timeline

- **Initial Response**: Within 48 hours
- **Status Updates**: Every 3-5 days until resolution
- **Resolution**: Varies based on complexity and severity

Credit will be provided in security advisories unless you prefer anonymity.

## Security Configuration

### Production Deployment Checklist

Before deploying to production:

- [ ] Set `ENVIRONMENT=production` environment variable
- [ ] Configure specific `allowed_origins` (no wildcards)
- [ ] Set `enable_cors` appropriately
- [ ] Configure `trusted_proxies` list if behind load balancer
- [ ] Use TLS for all Tetragon cluster connections
- [ ] Never use `insecure_skip_verify: true`
- [ ] Never use `auth.type: "none"` for production clusters
- [ ] Set appropriate `rate_limit_rps` based on expected load
- [ ] Configure log level to "info" or "warn" (not "debug")
- [ ] Set up monitoring and alerting
- [ ] Implement backup strategy if needed
- [ ] Review disaster recovery procedures

### Best Practices

**Configuration Security:**

- Never use `insecure_skip_verify: true` in production
- Restrict `allowed_origins` to specific domains (never use "*")
- Configure `trusted_proxies` if behind a reverse proxy
- Always use TLS for Tetragon cluster connections

**Network Security:**

- Deploy in a private network or DMZ
- Use network policies in Kubernetes deployments
- Implement authentication at reverse proxy layer
- Use Kubernetes RBAC for service account permissions
- Require authentication for all MCP API access

**Monitoring:**

- Watch for rate limit violations
- Alert on authentication failures
- Monitor event buffer size and retention
- Track unusual query patterns

## Security Features

### Current Security Measures

- **Input Validation**: All MCP requests validated
- **Error Handling**: Errors don't expose sensitive information
- **Docker Security**: Non-root containers with minimal privileges
- **gRPC Security**: Secure communication with Tetragon
- **Rate Limiting**: Configurable per-IP rate limiting

### Planned Enhancements

- Token-based authentication for MCP clients
- HTTPS/TLS encryption for MCP communication
- Comprehensive audit logging

## Known Security Considerations

### Tetragon Integration

- **Privileged Access**: Tetragon requires privileged kernel access
- **Data Sensitivity**: Security events may contain sensitive system information
- **Network Exposure**: Secure gRPC communication in production

### MCP Protocol

- **Data Exposure**: Security events exposed via HTTP API
  - Ensure proper access controls
  - Consider data sensitivity when exposing to LLMs
  - Implement request logging for audit trails
- **Rate Limiting**: Built-in rate limiter (default: 100 req/s per IP)
  - Adjust based on expected load
  - Consider additional limiting at reverse proxy
- **Authentication**: No built-in MCP-level authentication
  - Implement at reverse proxy/API gateway (recommended)
  - Use OAuth2, mTLS, or API keys at proxy layer
- **CORS Protection**: Configurable CORS settings
  - Wildcard origins blocked in production mode
  - Specify exact allowed origins

### Container Security

- **Host Access**: Tetragon container requires host-level access
- **Volume Mounts**: Sensitive host directories are mounted
- **Network**: Host networking required for Tetragon

## Vulnerability Disclosure

### Process

1. Private disclosure by security researchers
2. Verification and assessment
3. Fix development and testing
4. Public disclosure with credit
5. Patch release for affected versions

### Timeline

- **Critical**: 7-14 days from verification to patch
- **High**: 30 days from verification to patch
- **Medium/Low**: 60-90 days from verification to patch

## Contact

- **General Questions**: GitHub Discussions
- **Bug Reports**: GitHub Issues (non-security bugs only)

---

**Note**: Security is a shared responsibility. Follow security best practices and keep your installation updated.
