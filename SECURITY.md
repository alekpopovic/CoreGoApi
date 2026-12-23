# Reporting a security issue

Use GitHub private vulnerability reporting if the repository's Security tab offers it. Otherwise contact the repository owner privately through a verified contact on their profile. If neither is available, request a private contact channel without disclosing details publicly.

Include the commit, affected feature, impact and a minimal reproduction using disposable accounts. Remove credentials, personal data, private URLs and production logs. Avoid testing against live deployments.

Operators should revoke exposed credentials, review access and audit records, and preserve evidence privately. Keep the MFA encryption key backed up separately from database dumps. Replacing that key without migrating existing enrollments prevents users from signing in.
