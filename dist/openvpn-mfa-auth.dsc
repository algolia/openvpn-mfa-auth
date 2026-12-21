Format: 3.0 (native)
DEBTRANSFORM-RELEASE: 1
Source: openvpn-mfa-auth
Binary: openvpn-mfa-auth
Architecture: any
Version: 1.0.1
DEBTRANSFORM-TAR: openvpn-mfa-auth-1.0.1.tar.xz
Maintainer: Foundation Squad <foundation@algolia.com>
Homepage: https://github.com/algolia/openvpn-auth-okta
Standards-Version: 4.5.10
Build-Depends: debhelper, make, gcc, golang-1.26
Package-List:
 openvpn-mfa-auth deb base optional arch=any
 openvpn-mfa-auth-cli deb base optional arch=any
 libopenvpn-mfa-auth deb base optional arch=any
 libopenvpn-mfa-auth-dev deb base optional arch=all
 openvpn-mfa-auth-common deb base optional arch=all
