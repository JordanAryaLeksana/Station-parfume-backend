package seeders

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"backend/src/catalog"
	"backend/src/repository"

	"gorm.io/gorm"
)

// CatalogData adalah isi semua CSV katalog yang sudah diparse.
type CatalogData struct {
	Categories []CategoryRow
	Sizes      []SizeRow
	Scents     []ScentRow
	Variants   []PerfumeVariantRow
	General    []GeneralRow
	Renames    []RenameRow
}

type Counter struct{ Created, Updated int }

func (c Counter) String() string { return fmt.Sprintf("%d baru, %d diperbarui", c.Created, c.Updated) }

type CatalogReport struct {
	Categories, Sizes, Products, Scents, Variants Counter
	PricesApplied                                 int // baris varian_parfum.csv / produk_umum.csv yang mengubah harga/status
	PricesKept                                    int
	StockChanged                                  int // varian yang stoknya berubah (tercatat di stock_movements)
	Archived                                      int // produk/wangian yang tidak ada lagi di CSV (dinonaktifkan)
	Unpriced                                      int // wangian aktif tanpa tarif + produk umum tanpa harga (tidak tampil)
	Renamed                                       int
	TextsKept                                     []string
	TextsOverwritten                              int
	Adopted                                       []string
	Removed                                       []string
}

type SeedOptions struct {
	DryRun         bool
	OverwriteTexts bool
}

// ErrDryRun dikembalikan SeedCatalog saat DryRun=true; semua perubahan di-rollback.
var ErrDryRun = errors.New("dry run: semua perubahan di-rollback")

// SeedCatalog meng-upsert semua data dalam SATU transaksi; kalau ada error,
// tidak ada yang tersimpan. Tidak ada yang dihapus: produk/wangian yang tidak
// ada lagi di CSV hanya dinonaktifkan, dan produk yang dibuat dari halaman admin
// tidak disentuh sampai kodenya ditulis di CSV. Varian yang tidak disebut di varian_parfum.csv
// dan kolom yang kosong tidak diubah. Harga (tarif per ml, harga botol, harga
// khusus, harga produk umum) diatur dari halaman admin: CSV hanya mengisi yang
// masih kosong. Teks produk yang sudah diubah dari halaman admin tidak ditimpa,
// kecuali dengan OverwriteTexts.
func SeedCatalog(db *gorm.DB, d CatalogData, opts SeedOptions) (*CatalogReport, error) {
	rep := &CatalogReport{}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := applyRenames(tx, d.Renames, rep); err != nil {
			return err
		}
		catIDs, err := upsertCategories(tx, d.Categories, rep)
		if err != nil {
			return err
		}
		sizes, err := upsertSizes(tx, d.Sizes, rep)
		if err != nil {
			return err
		}
		sizeIDs := map[int]uint{}
		for _, sz := range sizes {
			sizeIDs[sz.VolumeML] = sz.ID
		}
		scentIDs, removedScents, err := upsertPerfumes(tx, d.Scents, catIDs, sizeIDs, opts, rep)
		if err != nil {
			return err
		}
		variants, err := generatePerfumeVariants(tx, d.Scents, scentIDs, rep)
		if err != nil {
			return err
		}
		if err := applyPerfumeVariants(tx, d.Variants, variants, removedScents, rep); err != nil {
			return err
		}
		if err := upsertGeneral(tx, d.General, catIDs, opts, rep); err != nil {
			return err
		}
		var noRate, noPrice int64
		if err := tx.Model(&repository.Scent{}).
			Joins("JOIN products p ON p.id = scents.product_id AND p.status = ?", repository.ProductStatusActive).
			Where("scents.is_active AND (scents.price_per_ml_murni IS NULL OR scents.price_per_ml_campur IS NULL)").Count(&noRate).Error; err != nil {
			return err
		}
		if err := tx.Model(&repository.Variant{}).
			Joins("JOIN products p ON p.id = variants.product_id AND p.removed_at IS NULL").
			Where("variants.scent_id IS NULL AND variants.price IS NULL").Count(&noPrice).Error; err != nil {
			return err
		}
		rep.Unpriced = int(noRate + noPrice)
		if opts.DryRun {
			return ErrDryRun
		}
		return nil
	})
	return rep, err
}

func applyRenames(tx *gorm.DB, rows []RenameRow, rep *CatalogReport) error {
	for _, r := range rows {
		fail := func(err error) error { return fmt.Errorf("%s baris %d: %w", RenameFile, r.Line, err) }
		suffix := gorm.Expr("? || substr(code, ?)", r.To, len(r.From)+1)
		switch r.Kind {
		case RenameProduct:
			var p repository.Product
			found, err := findOne(tx, &p, "code = ?", r.From)
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			var n int64
			if err := tx.Model(&repository.Product{}).Where("(code = ? OR slug = ?) AND id <> ?", r.To, r.To, p.ID).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return fail(fmt.Errorf("produk %q tidak bisa jadi %q: code/slug baru sudah dipakai produk lain", r.From, r.To))
			}
			if err := tx.Model(&p).Updates(map[string]any{"code": r.To, "slug": r.To}).Error; err != nil {
				return fail(err)
			}
			if err := tx.Model(&repository.Variant{}).Where("product_id = ? AND scent_id IS NULL AND (code = ? OR code LIKE ?)", p.ID, r.From, r.From+"-%").
				Update("code", suffix).Error; err != nil {
				return fail(err)
			}
		case RenameScent:
			var s repository.Scent
			found, err := findOne(tx, &s, "code = ?", r.From)
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			var n int64
			if err := tx.Model(&repository.Scent{}).Where("code = ? AND id <> ?", r.To, s.ID).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return fail(fmt.Errorf("wangian %q tidak bisa jadi %q: code baru sudah dipakai wangian lain", r.From, r.To))
			}
			if err := tx.Model(&s).Update("code", r.To).Error; err != nil {
				return fail(err)
			}
			if err := tx.Model(&repository.Variant{}).Where("scent_id = ? AND code LIKE ?", s.ID, r.From+"-%").Update("code", suffix).Error; err != nil {
				return fail(err)
			}
		case RenameVariant:
			var v repository.Variant
			found, err := findOne(tx, &v, "code = ? AND scent_id IS NULL", r.From)
			if err != nil {
				return err
			}
			if !found {
				continue
			}
			var n int64
			if err := tx.Model(&repository.Variant{}).Where("code = ? AND id <> ?", r.To, v.ID).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return fail(fmt.Errorf("varian %q tidak bisa jadi %q: code baru sudah dipakai varian lain", r.From, r.To))
			}
			if err := tx.Model(&v).Update("code", r.To).Error; err != nil {
				return fail(err)
			}
		}
		rep.Renamed++
	}
	return nil
}

func findOne[T any](tx *gorm.DB, out *T, query string, args ...any) (bool, error) {
	err := tx.Where(query, args...).First(out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func upsertCategories(tx *gorm.DB, rows []CategoryRow, rep *CatalogReport) (map[string]uint, error) {
	ids := map[string]uint{}
	var existing []repository.Category
	if err := tx.Find(&existing).Error; err != nil {
		return nil, err
	}
	for _, c := range existing {
		ids[c.Slug] = c.ID
	}
	for i, r := range rows {
		slug := Slugify(r.Name)
		var c repository.Category
		found, err := findOne(tx, &c, "slug = ?", slug)
		if err != nil {
			return nil, err
		}
		if found {
			err = tx.Model(&c).Updates(map[string]any{"name": r.Name, "sort_order": i, "is_active": true}).Error
			rep.Categories.Updated++
		} else {
			c = repository.Category{Name: r.Name, Slug: slug, SortOrder: i, IsActive: true}
			err = tx.Create(&c).Error
			rep.Categories.Created++
		}
		if err != nil {
			return nil, fmt.Errorf("kategori %q: %w", r.Name, err)
		}
		ids[slug] = c.ID
	}
	return ids, nil
}

func categoryID(ids map[string]uint, name string) (uint, error) {
	id, ok := ids[Slugify(name)]
	if !ok {
		return 0, fmt.Errorf("kategori %q tidak ada (tambahkan ke categories.csv)", name)
	}
	return id, nil
}

// upsertSizes mengembalikan semua ukuran aktif, urut dari yang terkecil.
func upsertSizes(tx *gorm.DB, rows []SizeRow, rep *CatalogReport) ([]repository.Size, error) {
	for i, r := range rows {
		var s repository.Size
		found, err := findOne(tx, &s, "volume_ml = ?", r.VolumeML)
		if err != nil {
			return nil, err
		}
		if found {
			if s.BottlePrice != r.BottlePrice {
				rep.PricesKept++
			}
			err = tx.Model(&s).Updates(map[string]any{"label": r.Label, "weight_gram": r.WeightGram,
				"is_default": r.IsDefault, "sort_order": i, "is_active": true}).Error
			rep.Sizes.Updated++
		} else {
			s = repository.Size{Label: r.Label, VolumeML: r.VolumeML, BottlePrice: r.BottlePrice, WeightGram: r.WeightGram,
				IsDefault: r.IsDefault, SortOrder: i, IsActive: true}
			err = tx.Create(&s).Error
			rep.Sizes.Created++
		}
		if err != nil {
			return nil, fmt.Errorf("ukuran %d ml: %w", r.VolumeML, err)
		}
	}
	var all []repository.Size
	if err := tx.Where("is_active").Order("volume_ml").Find(&all).Error; err != nil {
		return nil, err
	}
	return all, nil
}

// upsertPerfumes: 1 group_code = 1 produk parfum, 1 baris = 1 wangian.
// Mengembalikan kode wangian → id.
func upsertPerfumes(tx *gorm.DB, rows []ScentRow, catIDs map[string]uint, sizeIDs map[int]uint, opts SeedOptions, rep *CatalogReport) (map[string]uint, map[string]bool, error) {
	scentIDs := map[string]uint{}
	removedScents := map[string]bool{}
	if len(rows) == 0 {
		return scentIDs, removedScents, nil
	}
	productIDs := map[string]uint{}
	inProduct := map[string]int{}
	textsKept := map[string]bool{}
	removedGroups := map[string]bool{}
	for _, r := range rows {
		if removedGroups[r.GroupCode] {
			removedScents[r.Code] = true
			continue
		}
		pid, ok := productIDs[r.GroupCode]
		if !ok {
			catID, err := categoryID(catIDs, r.Category)
			if err != nil {
				return nil, nil, fmt.Errorf("wangian.csv baris %d: %w", r.Line, err)
			}
			grade, n1, n2 := r.Grade, r.Note1, r.Note2
			status := repository.ProductStatusActive
			if !r.Active {
				status = repository.ProductStatusDraft
			}
			var p repository.Product
			found, err := findOne(tx, &p, "code = ?", r.GroupCode)
			if err != nil {
				return nil, nil, err
			}
			if found && p.RemovedAt != nil {
				removedGroups[r.GroupCode] = true
				removedScents[r.Code] = true
				rep.Removed = append(rep.Removed, p.Code)
				continue
			}
			if found {
				if p.Kind != repository.ProductKindPerfume {
					return nil, nil, fmt.Errorf("wangian.csv baris %d: group_code %s sudah dipakai produk umum", r.Line, r.GroupCode)
				}
				fields := map[string]any{"category_id": catID, "slug": r.GroupCode,
					"grade": grade, "status": status, "sort_order": len(productIDs), "seed_managed": true}
				if !p.SeedManaged {
					rep.Adopted = append(rep.Adopted, p.Code)
				}
				texts := map[string]any{"name": r.Group, "note_primary": n1, "note_secondary": n2}
				if r.InspiredBy != nil {
					texts["inspired_by"] = strPtr(*r.InspiredBy)
				}
				if r.Audience != nil {
					texts["audience"] = *r.Audience
				}
				if r.Occasions != nil {
					texts["occasions"] = r.Occasions
				}
				if r.Description != nil {
					texts["description"] = *r.Description
				}
				if keepTexts(&p, perfumeTextsDiffer(&p, r), opts, fields, rep) {
					textsKept[r.GroupCode] = true
				} else {
					maps.Copy(fields, texts)
				}
				err = tx.Model(&p).Updates(fields).Error
				rep.Products.Updated++
			} else {
				// Parfum diracik sendiri → stok tidak dihitung (TrackStock false), selalu tersedia.
				p = repository.Product{CategoryID: catID, Kind: repository.ProductKindPerfume, Code: r.GroupCode, Name: r.Group, Slug: r.GroupCode,
					Grade: &grade, Audience: r.Audience, Occasions: r.Occasions, NotePrimary: &n1, NoteSecondary: &n2,
					Status: status, SortOrder: len(productIDs), SeedManaged: true}
				if r.InspiredBy != nil {
					p.InspiredBy = strPtr(*r.InspiredBy)
				}
				if r.Description != nil {
					p.Description = *r.Description
				}
				err = tx.Create(&p).Error
				rep.Products.Created++
			}
			if err != nil {
				return nil, nil, fmt.Errorf("produk %s (wangian.csv baris %d): %w", r.GroupCode, r.Line, err)
			}
			pid = p.ID
			productIDs[r.GroupCode] = pid
			if err := syncProductSizes(tx, pid, r.Sizes, sizeIDs); err != nil {
				return nil, nil, fmt.Errorf("wangian.csv baris %d: %w", r.Line, err)
			}
		}

		var s repository.Scent
		found, err := findOne(tx, &s, "code = ?", r.Code)
		if err != nil {
			return nil, nil, err
		}
		order := inProduct[r.GroupCode]
		inProduct[r.GroupCode]++
		if found {
			if s.ProductID != pid {
				return nil, nil, fmt.Errorf("wangian.csv baris %d: code %s sudah milik produk lain; buat code baru", r.Line, r.Code)
			}
			// tarif di CSV hanya mengisi tarif yang masih kosong (tarif diatur dari halaman admin)
			upd := map[string]any{"sort_order": order, "is_active": true}
			if !textsKept[r.GroupCode] {
				upd["name"] = r.Name
			}
			if fillPrice(s.PricePerMLMurni, r.RateMurni, rep) {
				upd["price_per_ml_murni"] = *r.RateMurni
			}
			if fillPrice(s.PricePerMLCampur, r.RateCampur, rep) {
				upd["price_per_ml_campur"] = *r.RateCampur
			}
			err = tx.Model(&s).Updates(upd).Error
			rep.Scents.Updated++
		} else {
			s = repository.Scent{ProductID: pid, Code: r.Code, Name: r.Name, SortOrder: order, IsActive: true,
				PricePerMLMurni: r.RateMurni, PricePerMLCampur: r.RateCampur}
			err = tx.Create(&s).Error
			rep.Scents.Created++
		}
		if err != nil {
			return nil, nil, fmt.Errorf("wangian %s (wangian.csv baris %d): %w", r.Code, r.Line, err)
		}
		scentIDs[r.Code] = s.ID
	}

	// Yang tidak ada lagi di wangian.csv dinonaktifkan (tidak dihapus), kecuali produk
	// yang dibuat dari halaman admin (seed_managed = false): itu tidak disentuh.
	res := tx.Model(&repository.Scent{}).
		Where("is_active AND code NOT IN ? AND product_id NOT IN (?)", keys(scentIDs),
			tx.Unscoped().Model(&repository.Product{}).Select("id").Where("NOT seed_managed OR removed_at IS NOT NULL")).
		Update("is_active", false)
	if res.Error != nil {
		return nil, nil, res.Error
	}
	rep.Archived += int(res.RowsAffected)
	res = tx.Model(&repository.Product{}).
		Where("kind = ? AND seed_managed AND status <> ? AND code NOT IN ?", repository.ProductKindPerfume, repository.ProductStatusArchived, keys(productIDs)).
		Update("status", repository.ProductStatusArchived)
	if res.Error != nil {
		return nil, nil, res.Error
	}
	rep.Archived += int(res.RowsAffected)
	var fromAdmin []repository.Product
	if err := tx.Where("kind = ? AND NOT seed_managed", repository.ProductKindPerfume).Find(&fromAdmin).Error; err != nil {
		return nil, nil, err
	}
	for _, p := range fromAdmin {
		order, err := catalog.PerfumeSortOrder(tx, p.Name)
		if err != nil {
			return nil, nil, err
		}
		if order == p.SortOrder {
			continue
		}
		if err := tx.Model(&repository.Product{}).Where("id = ?", p.ID).UpdateColumn("sort_order", order).Error; err != nil {
			return nil, nil, err
		}
	}
	return scentIDs, removedScents, nil
}

func keepTexts(p *repository.Product, differs bool, opts SeedOptions, fields map[string]any, rep *CatalogReport) bool {
	if p.TextsEditedAt == nil {
		return false
	}
	if opts.OverwriteTexts {
		fields["texts_edited_at"] = nil
		rep.TextsOverwritten++
		return false
	}
	if differs {
		rep.TextsKept = append(rep.TextsKept, p.Code)
	}
	return true
}

func perfumeTextsDiffer(p *repository.Product, r ScentRow) bool {
	text := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	return p.Name != r.Group || text(p.NotePrimary) != r.Note1 || text(p.NoteSecondary) != r.Note2 ||
		(r.InspiredBy != nil && text(p.InspiredBy) != *r.InspiredBy) ||
		(r.Audience != nil && text(p.Audience) != *r.Audience) ||
		(r.Occasions != nil && !slices.Equal(p.Occasions, r.Occasions)) ||
		(r.Description != nil && p.Description != *r.Description)
}

func variantKey(scentCode string, ml int, conc string) string {
	return fmt.Sprintf("%s|%d|%s", scentCode, ml, conc)
}

// syncProductSizes menyetel ukuran khusus produk (product_sizes). Daftar kosong =
// produk memakai ukuran default.
func syncProductSizes(tx *gorm.DB, productID uint, mls []int, sizeIDs map[int]uint) error {
	if err := tx.Where("product_id = ?", productID).Delete(&repository.ProductSize{}).Error; err != nil {
		return err
	}
	for _, ml := range mls {
		id, ok := sizeIDs[ml]
		if !ok {
			return fmt.Errorf("ukuran %d ml tidak ada di sizes.csv", ml)
		}
		if err := tx.Create(&repository.ProductSize{ProductID: productID, SizeID: id}).Error; err != nil {
			return err
		}
	}
	return nil
}

// generatePerfumeVariants = tombol "Buat kombinasi": setiap wangian × ukuran produk
// (khusus atau default) × murni/campur dibuat kalau belum ada. Harga mengikuti rumus.
func generatePerfumeVariants(tx *gorm.DB, rows []ScentRow, scentIDs map[string]uint, rep *CatalogReport) (map[string]uint, error) {
	out := map[string]uint{}
	sizesOf := map[uint][]repository.Size{}
	for _, r := range rows {
		id, ok := scentIDs[r.Code]
		if !ok {
			continue
		}
		var s repository.Scent
		if err := tx.First(&s, id).Error; err != nil {
			return nil, err
		}
		sizes, ok := sizesOf[s.ProductID]
		if !ok {
			var err error
			if sizes, err = catalog.SizesForProduct(tx, s.ProductID); err != nil {
				return nil, err
			}
			sizesOf[s.ProductID] = sizes
		}
		n, err := catalog.EnsureScentVariants(tx, s, sizes, func(v repository.Variant, size repository.Size, conc string) {
			out[variantKey(r.Code, size.VolumeML, conc)] = v.ID
		})
		if err != nil {
			return nil, fmt.Errorf("varian %s: %w", r.Code, err)
		}
		rep.Variants.Created += n
	}
	return out, nil
}

func applyPerfumeVariants(tx *gorm.DB, rows []PerfumeVariantRow, variants map[string]uint, removedScents map[string]bool, rep *CatalogReport) error {
	for _, r := range rows {
		if removedScents[r.ScentCode] {
			continue
		}
		id, ok := variants[variantKey(r.ScentCode, r.VolumeML, r.Concentration)]
		if !ok {
			return fmt.Errorf("varian_parfum.csv baris %d: %s %d ml %s tidak dikenal (scent_code harus ada di wangian.csv dan ukurannya dijual untuk produk itu)",
				r.Line, r.ScentCode, r.VolumeML, r.Concentration)
		}
		price := r.SpecialPrice
		if price != nil {
			var v repository.Variant
			if err := tx.Select("price").First(&v, id).Error; err != nil {
				return fmt.Errorf("varian_parfum.csv baris %d: %w", r.Line, err)
			}
			if !fillPrice(v.Price, price, rep) {
				price = nil
			}
		}
		if err := applyVariant(tx, id, price, r.CompareAtPrice, r.Active, r.Stock, false, rep); err != nil {
			return fmt.Errorf("varian_parfum.csv baris %d: %w", r.Line, err)
		}
	}
	return nil
}

func fillPrice(current, fromCSV *int64, rep *CatalogReport) bool {
	if fromCSV == nil {
		return false
	}
	if current == nil {
		return true
	}
	if *current != *fromCSV {
		rep.PricesKept++
	}
	return false
}

// applyVariant menerapkan 1 baris CSV ke varian. Kolom kosong = TIDAK diubah,
// jadi harga/stok yang sudah diisi admin lewat API tidak terhapus saat seeder
// dijalankan ulang. Produk umum: harga yang masih kosong diisi → varian aktif
// (activateOnPrice); harga yang sudah ada tidak ditimpa.
func applyVariant(tx *gorm.DB, id uint, price, compare *int64, active *bool, stock *int, activateOnPrice bool, rep *CatalogReport) error {
	upd := map[string]any{}
	if price != nil {
		upd["price"] = *price
		if activateOnPrice {
			upd["is_active"] = true
		}
	}
	if compare != nil {
		upd["compare_at_price"] = *compare
	}
	if active != nil {
		upd["is_active"] = *active
	}
	if len(upd) > 0 {
		if err := tx.Model(&repository.Variant{}).Where("id = ?", id).Updates(upd).Error; err != nil {
			return err
		}
		rep.PricesApplied++
	}
	if stock != nil {
		changed, err := catalog.SetStock(tx, id, *stock, repository.MovementOpname, nil, nil)
		if err != nil {
			return err
		}
		if changed {
			rep.StockChanged++
		}
	}
	return nil
}

func upsertGeneral(tx *gorm.DB, rows []GeneralRow, catIDs map[string]uint, opts SeedOptions, rep *CatalogReport) error {
	productIDs := map[string]uint{}
	labelsKept := map[uint]bool{}
	variantOrder := map[uint]int{}
	removed := map[string]bool{}
	for _, r := range rows {
		if removed[r.ProductCode] {
			continue
		}
		pid, ok := productIDs[r.ProductCode]
		if !ok {
			catID, err := categoryID(catIDs, r.Category)
			if err != nil {
				return fmt.Errorf("produk_umum.csv baris %d: %w", r.Line, err)
			}
			var p repository.Product
			found, err := findOne(tx, &p, "code = ?", r.ProductCode)
			if err != nil {
				return err
			}
			if found && p.RemovedAt != nil {
				removed[r.ProductCode] = true
				rep.Removed = append(rep.Removed, p.Code)
				continue
			}
			if found {
				if p.Kind != repository.ProductKindGeneral {
					return fmt.Errorf("produk_umum.csv baris %d: product_code %s sudah dipakai produk parfum", r.Line, r.ProductCode)
				}
				fields := map[string]any{"category_id": catID, "slug": r.ProductCode,
					"weight_gram": r.WeightGram, "status": repository.ProductStatusActive, "sort_order": 1000 + len(productIDs), "seed_managed": true}
				if !p.SeedManaged {
					rep.Adopted = append(rep.Adopted, p.Code)
				}
				kept := keepTexts(&p, p.Name != r.ProductName, opts, fields, rep)
				if !kept {
					fields["name"] = r.ProductName
				}
				labelsKept[p.ID] = kept
				err = tx.Model(&p).Updates(fields).Error
				rep.Products.Updated++
			} else {
				// Produk umum = barang jadi → stok dihitung (bisa dimatikan admin per produk).
				p = repository.Product{CategoryID: catID, Kind: repository.ProductKindGeneral, Code: r.ProductCode, Name: r.ProductName,
					Slug: r.ProductCode, WeightGram: r.WeightGram, TrackStock: true, Status: repository.ProductStatusActive, SortOrder: 1000 + len(productIDs), SeedManaged: true}
				err = tx.Create(&p).Error
				rep.Products.Created++
			}
			if err != nil {
				return fmt.Errorf("produk %s (produk_umum.csv baris %d): %w", r.ProductCode, r.Line, err)
			}
			pid = p.ID
			productIDs[r.ProductCode] = pid
		}

		var v repository.Variant
		order := variantOrder[pid]
		variantOrder[pid]++
		code := repository.VariantCode(r.ProductCode, "", 0, "", Slugify(r.Label))
		q := tx.Where("product_id = ? AND scent_id IS NULL", pid)
		if r.Label == "" {
			q = q.Where("(label IS NULL OR code = ?)", code)
		} else {
			q = q.Where("(lower(label) = lower(?) OR code = ?)", r.Label, code)
		}
		err := q.First(&v).Error
		switch {
		case err == nil:
			upd := map[string]any{"sort_order": order}
			current := ""
			if v.Label != nil {
				current = *v.Label
			}
			if !labelsKept[pid] {
				upd["label"] = strPtr(r.Label)
			} else if current != r.Label && !slices.Contains(rep.TextsKept, r.ProductCode) {
				rep.TextsKept = append(rep.TextsKept, r.ProductCode)
			}
			if err := tx.Model(&v).Updates(upd).Error; err != nil {
				return err
			}
			rep.Variants.Updated++
		case errors.Is(err, gorm.ErrRecordNotFound):
			v = repository.Variant{ProductID: pid, Label: strPtr(r.Label), SortOrder: order, Code: code}
			if err := tx.Create(&v).Error; err != nil {
				return fmt.Errorf("produk_umum.csv baris %d: %w", r.Line, err)
			}
			rep.Variants.Created++
		default:
			return err
		}
		price := r.Price
		if !fillPrice(v.Price, price, rep) {
			price = nil
		}
		if err := applyVariant(tx, v.ID, price, nil, r.Active, r.Stock, true, rep); err != nil {
			return fmt.Errorf("produk_umum.csv baris %d: %w", r.Line, err)
		}
	}
	return nil
}
