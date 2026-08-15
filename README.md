# Broodis Affiliate Management System - Backend API

Ini adalah *source code* backend untuk aplikasi **Affiliate Management System** milik Broodis. Backend ini dibangun menggunakan arsitektur REST API untuk melayani dashboard frontend, mengelola data secara efisien, serta menangani sinkronisasi dataset berukuran besar dari berbagai marketplace.

## 🚀 Tech Stack
* **Bahasa Pemrograman:** Go (Golang)
* **Database:** MySQL
* **Autentikasi:** JWT (JSON Web Tokens)

---

## ⚙️ Fitur Utama (Core Services)

1. **Authentication Service:** Menangani proses *login* administrator dan memvalidasi akses *endpoint* menggunakan JWT.
2. **Dashboard & Analytics API:** Melakukan agregasi data (GMV, Refund, Estimasi Komisi, Impresi, CTR) secara *real-time* untuk dikirimkan ke frontend.
3. **Data Synchronization Engine:** Memiliki modul khusus untuk memproses dan *parsing* file *upload* (Excel/CSV) dari *Orders*, *Live*, dan *Video Performance*, kemudian melakukan *bulk insert/upsert* ke MySQL.
4. **Tier & Commission Engine:** Logika backend untuk mengalkulasi estimasi komisi berdasarkan target *tier* (Top, Mid, Micro, Nano) secara dinamis sesuai konfigurasi.

---

## 🛠️ Persyaratan Sistem (Prerequisites)

Pastikan aplikasi berikut sudah terinstal di perangkat Anda:
* [Go](https://go.dev/dl/) (Minimal versi 1.20+)
* MySQL Server (berjalan di lokal atau server *staging*)

---

## 💻 Cara Menjalankan Aplikasi di Lokal

### 1. Kloning Repositori
```bash
git clone <repository-url-backend>
cd <nama-folder-backend>
