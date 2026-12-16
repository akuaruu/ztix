// Package integration berisi test integrasi ZTix: handler HTTP, service, dan
// repository asli dijalankan terhadap PostgreSQL sungguhan. Hanya payment
// gateway yang diganti test double, sehingga tidak ada panggilan ke Xendit.
//
// Cara menjalankan ada di README.md di folder ini.
package integration
