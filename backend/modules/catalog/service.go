package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Permissions this module adds to the RBAC catalogue.
var Permissions = []string{"catalog.view", "catalog.manage"}

// Errors the handler shows to the user.
var (
	ErrNotFound         = errors.New("not found")
	ErrNameRequired     = errors.New("name is required")
	ErrBadPrice         = errors.New("price must be more than K0")
	ErrBadStock         = errors.New("stock can't be negative")
	ErrBadCategory      = errors.New("category not found")
	ErrBadImageURL      = errors.New("image link must start with https://")
	ErrNoStorage        = errors.New("file storage is not set up; add the photo by link instead")
	ErrBadImage         = errors.New("photo must be a JPEG or PNG of at most 5 MB")
	ErrVariantNeeded    = errors.New("this product has variants, so choose one")
	ErrVariantNotFound  = errors.New("variant not found")
	ErrDuplicateVariant = errors.New("two variants have the same name")
)

// MaxImageBytes is the largest photo WhatsApp accepts (5 MB).
const MaxImageBytes = 5 << 20

// Service manages the catalogue. Every call takes a tenant-scoped session.
type Service interface {
	Categories(db *gorm.DB, activeOnly bool) ([]CategoryDTO, error)
	CreateCategory(db *gorm.DB, req CategoryRequest) (*CategoryDTO, error)
	UpdateCategory(db *gorm.DB, id string, req CategoryRequest) (*CategoryDTO, error)
	DeleteCategory(db *gorm.DB, id string) error

	// Products lists products, newest sort order first. categoryID "" means
	// all; "none" means products without a category.
	Products(db *gorm.DB, f ProductFilter) ([]ProductDTO, int64, error)
	Product(db *gorm.DB, id string) (*ProductDTO, error)
	CreateProduct(db *gorm.DB, req ProductRequest) (*ProductDTO, error)
	UpdateProduct(db *gorm.DB, id string, req ProductRequest) (*ProductDTO, error)
	SetStock(db *gorm.DB, id string, req StockRequest) (*ProductDTO, error)
	DeleteProduct(db *gorm.DB, id string) error

	AddImageURL(db *gorm.DB, productID, link string) (*ProductDTO, error)
	UploadImage(db *gorm.DB, productID string, data []byte) (*ProductDTO, error)
	DeleteImage(db *gorm.DB, productID, imageID string) (*ProductDTO, error)

	// Price returns what one unit costs and a display name, checking that
	// the product (and variant, when it has variants) can be sold.
	Price(db *gorm.DB, productID uuid.UUID, variantID *uuid.UUID) (*Priced, error)
}

// ProductFilter narrows a product list.
type ProductFilter struct {
	CategoryID string
	ActiveOnly bool
	Search     string
	Offset     int
	Limit      int
}

// Priced is one sellable unit.
type Priced struct {
	Product    Product
	Variant    *Variant
	Name       string // "Chitenge (Blue)"
	PriceNgwee int64
}

type service struct {
	app *global.App
}

// NewService creates the catalogue service.
func NewService(app *global.App) Service {
	return &service{app: app}
}

func parseID(id string) (uuid.UUID, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return u, nil
}

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// ---- categories ----

func (s *service) Categories(scoped *gorm.DB, activeOnly bool) ([]CategoryDTO, error) {
	q := scoped.Model(&Category{}).Order("sort_order, name")
	if activeOnly {
		q = q.Where("is_active")
	}
	var cats []Category
	if err := q.Find(&cats).Error; err != nil {
		return nil, err
	}
	type count struct {
		CategoryID uuid.UUID
		N          int64
	}
	var counts []count
	cq := scoped.Model(&Product{}).Select("category_id, count(*) AS n").Where("category_id IS NOT NULL")
	if activeOnly {
		cq = cq.Where("is_active")
	}
	if err := cq.Group("category_id").Scan(&counts).Error; err != nil {
		return nil, err
	}
	byCat := map[uuid.UUID]int64{}
	for _, c := range counts {
		byCat[c.CategoryID] = c.N
	}
	out := make([]CategoryDTO, 0, len(cats))
	for _, c := range cats {
		out = append(out, CategoryDTO{ID: c.ID, Name: c.Name, SortOrder: c.SortOrder, IsActive: c.IsActive, Products: byCat[c.ID]})
	}
	return out, nil
}

func (s *service) CreateCategory(scoped *gorm.DB, req CategoryRequest) (*CategoryDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrNameRequired
	}
	c := Category{Name: name, SortOrder: req.SortOrder, IsActive: req.IsActive == nil || *req.IsActive}
	if err := scoped.Create(&c).Error; err != nil {
		return nil, err
	}
	if !c.IsActive { // GORM skips false for a column with a default
		scoped.Model(&Category{}).Where("id = ?", c.ID).Update("is_active", false)
	}
	return &CategoryDTO{ID: c.ID, Name: c.Name, SortOrder: c.SortOrder, IsActive: c.IsActive}, nil
}

func (s *service) UpdateCategory(scoped *gorm.DB, id string, req CategoryRequest) (*CategoryDTO, error) {
	cid, err := parseID(id)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrNameRequired
	}
	updates := map[string]any{"name": name, "sort_order": req.SortOrder}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	res := scoped.Model(&Category{}).Where("id = ?", cid).Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	var c Category
	if err := scoped.First(&c, "id = ?", cid).Error; err != nil {
		return nil, notFound(err)
	}
	return &CategoryDTO{ID: c.ID, Name: c.Name, SortOrder: c.SortOrder, IsActive: c.IsActive}, nil
}

// DeleteCategory removes a category; its products stay, without a category.
func (s *service) DeleteCategory(scoped *gorm.DB, id string) error {
	cid, err := parseID(id)
	if err != nil {
		return err
	}
	return scoped.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ?", cid).Delete(&Category{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return tx.Model(&Product{}).Where("category_id = ?", cid).Update("category_id", nil).Error
	})
}

// ---- products ----

func (s *service) Products(scoped *gorm.DB, f ProductFilter) ([]ProductDTO, int64, error) {
	q := scoped.Model(&Product{})
	switch f.CategoryID {
	case "":
	case "none":
		q = q.Where("category_id IS NULL")
	default:
		cid, err := parseID(f.CategoryID)
		if err != nil {
			return nil, 0, ErrBadCategory
		}
		q = q.Where("category_id = ?", cid)
	}
	if f.ActiveOnly {
		q = q.Where("is_active")
	}
	if term := strings.TrimSpace(f.Search); term != "" {
		like := "%" + strings.NewReplacer("%", `\%`, "_", `\_`).Replace(term) + "%"
		q = q.Where("(name ILIKE ? OR description ILIKE ?)", like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var products []Product
	if err := q.Order("sort_order, name").Offset(max(f.Offset, 0)).Limit(limit).Find(&products).Error; err != nil {
		return nil, 0, err
	}
	dtos, err := s.toDTOs(scoped, products, f.ActiveOnly)
	return dtos, total, err
}

func (s *service) Product(scoped *gorm.DB, id string) (*ProductDTO, error) {
	pid, err := parseID(id)
	if err != nil {
		return nil, err
	}
	return s.load(scoped, pid)
}

func (s *service) load(scoped *gorm.DB, id uuid.UUID) (*ProductDTO, error) {
	var p Product
	if err := scoped.First(&p, "id = ?", id).Error; err != nil {
		return nil, notFound(err)
	}
	dtos, err := s.toDTOs(scoped, []Product{p}, false)
	if err != nil {
		return nil, err
	}
	return &dtos[0], nil
}

func (s *service) toDTOs(scoped *gorm.DB, products []Product, activeVariantsOnly bool) ([]ProductDTO, error) {
	out := make([]ProductDTO, 0, len(products))
	if len(products) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	var variants []Variant
	vq := scoped.Where("product_id IN ?", ids).Order("sort_order, name")
	if activeVariantsOnly {
		vq = vq.Where("is_active")
	}
	if err := vq.Find(&variants).Error; err != nil {
		return nil, err
	}
	var images []Image
	if err := scoped.Where("product_id IN ?", ids).Order("sort_order, created_at").Find(&images).Error; err != nil {
		return nil, err
	}
	vs := map[uuid.UUID][]VariantDTO{}
	for _, v := range variants {
		price, override := int64(0), v.PriceNgwee != nil
		if override {
			price = *v.PriceNgwee
		}
		vs[v.ProductID] = append(vs[v.ProductID], VariantDTO{ID: v.ID, Name: v.Name, PriceNgwee: price, Override: override, StockQty: v.StockQty, IsActive: v.IsActive})
	}
	imgs := map[uuid.UUID][]ImageDTO{}
	for _, im := range images {
		imgs[im.ProductID] = append(imgs[im.ProductID], ImageDTO{ID: im.ID, URL: im.URL})
	}
	for _, p := range products {
		d := ProductDTO{
			ID: p.ID, CategoryID: p.CategoryID, Name: p.Name, Description: p.Description,
			PriceNgwee: p.PriceNgwee, Price: Format(p.PriceNgwee), TrackStock: p.TrackStock,
			StockQty: p.StockQty, IsActive: p.IsActive, SortOrder: p.SortOrder,
			UnspscCode: p.UnspscCode, TaxCategory: p.TaxCategory,
			Variants: vs[p.ID], Images: imgs[p.ID],
		}
		if d.Variants == nil {
			d.Variants = []VariantDTO{}
		}
		if d.Images == nil {
			d.Images = []ImageDTO{}
		}
		if len(d.Variants) > 0 {
			d.StockQty = 0
			for i := range d.Variants {
				if !d.Variants[i].Override {
					d.Variants[i].PriceNgwee = p.PriceNgwee
				}
				if d.Variants[i].IsActive {
					d.StockQty += d.Variants[i].StockQty
				}
			}
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *service) validate(scoped *gorm.DB, req *ProductRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return ErrNameRequired
	}
	// Mobile money can't charge K0, so every sellable thing needs a price.
	// The base price may be left at 0 only when each option has its own.
	if req.PriceNgwee < 0 {
		return ErrBadPrice
	}
	if req.PriceNgwee == 0 {
		if len(req.Variants) == 0 {
			return ErrBadPrice
		}
		for _, v := range req.Variants {
			if v.PriceNgwee == nil {
				return ErrBadPrice
			}
		}
	}
	if req.StockQty < 0 {
		return ErrBadStock
	}
	if req.CategoryID != nil {
		var n int64
		if err := scoped.Model(&Category{}).Where("id = ?", *req.CategoryID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return ErrBadCategory
		}
	}
	seen := map[string]bool{}
	for i := range req.Variants {
		v := &req.Variants[i]
		v.Name = strings.TrimSpace(v.Name)
		if v.Name == "" {
			return fmt.Errorf("variant %d: %w", i+1, ErrNameRequired)
		}
		key := strings.ToLower(v.Name)
		if seen[key] {
			return ErrDuplicateVariant
		}
		seen[key] = true
		if v.PriceNgwee != nil && *v.PriceNgwee <= 0 {
			return ErrBadPrice
		}
		if v.StockQty < 0 {
			return ErrBadStock
		}
	}
	return nil
}

func (s *service) CreateProduct(scoped *gorm.DB, req ProductRequest) (*ProductDTO, error) {
	if err := s.validate(scoped, &req); err != nil {
		return nil, err
	}
	p := Product{
		CategoryID: req.CategoryID, Name: req.Name, Description: strings.TrimSpace(req.Description),
		PriceNgwee: req.PriceNgwee, TrackStock: true, StockQty: req.StockQty, IsActive: true,
		SortOrder: req.SortOrder, UnspscCode: req.UnspscCode, TaxCategory: req.TaxCategory,
	}
	err := scoped.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		// Columns with defaults ignore false on create.
		fix := map[string]any{}
		if req.TrackStock != nil && !*req.TrackStock {
			fix["track_stock"] = false
		}
		if req.IsActive != nil && !*req.IsActive {
			fix["is_active"] = false
		}
		if len(fix) > 0 {
			if err := tx.Model(&Product{}).Where("id = ?", p.ID).Updates(fix).Error; err != nil {
				return err
			}
		}
		return s.syncVariants(tx, p.ID, req.Variants)
	})
	if err != nil {
		return nil, err
	}
	return s.load(scoped, p.ID)
}

func (s *service) UpdateProduct(scoped *gorm.DB, id string, req ProductRequest) (*ProductDTO, error) {
	pid, err := parseID(id)
	if err != nil {
		return nil, err
	}
	if err := s.validate(scoped, &req); err != nil {
		return nil, err
	}
	updates := map[string]any{
		"category_id": req.CategoryID, "name": req.Name, "description": strings.TrimSpace(req.Description),
		"price_ngwee": req.PriceNgwee, "stock_qty": req.StockQty, "sort_order": req.SortOrder,
		"unspsc_code": req.UnspscCode, "tax_category": req.TaxCategory,
	}
	if req.TrackStock != nil {
		updates["track_stock"] = *req.TrackStock
	}
	if req.IsActive != nil {
		updates["is_active"] = *req.IsActive
	}
	err = scoped.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Product{}).Where("id = ?", pid).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return s.syncVariants(tx, pid, req.Variants)
	})
	if err != nil {
		return nil, err
	}
	return s.load(scoped, pid)
}

// syncVariants makes the product's variants match the request: listed ids are
// updated, new ones added, the rest removed.
func (s *service) syncVariants(tx *gorm.DB, productID uuid.UUID, inputs []VariantInput) error {
	var existing []Variant
	if err := tx.Where("product_id = ?", productID).Find(&existing).Error; err != nil {
		return err
	}
	keep := map[uuid.UUID]bool{}
	for i, in := range inputs {
		active := in.IsActive == nil || *in.IsActive
		if in.ID != nil {
			found := false
			for _, e := range existing {
				if e.ID == *in.ID {
					found = true
				}
			}
			if !found {
				return ErrVariantNotFound
			}
			keep[*in.ID] = true
			if err := tx.Model(&Variant{}).Where("id = ?", *in.ID).Updates(map[string]any{
				"name": in.Name, "price_ngwee": in.PriceNgwee, "stock_qty": in.StockQty, "is_active": active, "sort_order": i,
			}).Error; err != nil {
				return err
			}
			continue
		}
		v := Variant{ProductID: productID, Name: in.Name, PriceNgwee: in.PriceNgwee, StockQty: in.StockQty, IsActive: true, SortOrder: i}
		if err := tx.Create(&v).Error; err != nil {
			return err
		}
		if !active {
			if err := tx.Model(&Variant{}).Where("id = ?", v.ID).Update("is_active", false).Error; err != nil {
				return err
			}
		}
	}
	for _, e := range existing {
		if !keep[e.ID] {
			if err := tx.Where("id = ?", e.ID).Delete(&Variant{}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *service) SetStock(scoped *gorm.DB, id string, req StockRequest) (*ProductDTO, error) {
	pid, err := parseID(id)
	if err != nil {
		return nil, err
	}
	if req.StockQty < 0 {
		return nil, ErrBadStock
	}
	var res *gorm.DB
	if req.VariantID != nil {
		res = scoped.Model(&Variant{}).Where("id = ? AND product_id = ?", *req.VariantID, pid).Update("stock_qty", req.StockQty)
	} else {
		var n int64
		if err := scoped.Model(&Variant{}).Where("product_id = ?", pid).Count(&n).Error; err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, ErrVariantNeeded
		}
		res = scoped.Model(&Product{}).Where("id = ?", pid).Update("stock_qty", req.StockQty)
	}
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		if req.VariantID != nil {
			return nil, ErrVariantNotFound
		}
		return nil, ErrNotFound
	}
	return s.load(scoped, pid)
}

func (s *service) DeleteProduct(scoped *gorm.DB, id string) error {
	pid, err := parseID(id)
	if err != nil {
		return err
	}
	res := scoped.Where("id = ?", pid).Delete(&Product{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- images ----

func (s *service) exists(scoped *gorm.DB, pid uuid.UUID) error {
	var n int64
	if err := scoped.Model(&Product{}).Where("id = ?", pid).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *service) nextImageOrder(scoped *gorm.DB, pid uuid.UUID) int {
	var n int64
	scoped.Model(&Image{}).Where("product_id = ?", pid).Count(&n)
	return int(n)
}

func (s *service) AddImageURL(scoped *gorm.DB, productID, link string) (*ProductDTO, error) {
	pid, err := parseID(productID)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, ErrBadImageURL
	}
	if err := s.exists(scoped, pid); err != nil {
		return nil, err
	}
	img := Image{ProductID: pid, URL: u.String(), SortOrder: s.nextImageOrder(scoped, pid)}
	if err := scoped.Create(&img).Error; err != nil {
		return nil, err
	}
	return s.load(scoped, pid)
}

func (s *service) UploadImage(scoped *gorm.DB, productID string, data []byte) (*ProductDTO, error) {
	pid, err := parseID(productID)
	if err != nil {
		return nil, err
	}
	if s.app.Upload == nil {
		return nil, ErrNoStorage
	}
	ext := imageExt(data)
	if ext == "" || len(data) > MaxImageBytes {
		return nil, ErrBadImage
	}
	if err := s.exists(scoped, pid); err != nil {
		return nil, err
	}
	key := path.Join(db.TenantOf(scoped), "products", pid.String(), uuid.NewString()+ext)
	link, err := s.app.Upload.Upload("media", key, data)
	if err != nil {
		return nil, fmt.Errorf("store photo: %w", err)
	}
	img := Image{ProductID: pid, URL: link, StorageKey: key, SortOrder: s.nextImageOrder(scoped, pid)}
	if err := scoped.Create(&img).Error; err != nil {
		return nil, err
	}
	return s.load(scoped, pid)
}

// imageExt recognises the photo formats WhatsApp sends as images.
func imageExt(data []byte) string {
	switch {
	case len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return ".jpg"
	case len(data) > 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return ".png"
	}
	return ""
}

func (s *service) DeleteImage(scoped *gorm.DB, productID, imageID string) (*ProductDTO, error) {
	pid, err := parseID(productID)
	if err != nil {
		return nil, err
	}
	iid, err := parseID(imageID)
	if err != nil {
		return nil, err
	}
	var img Image
	if err := scoped.First(&img, "id = ? AND product_id = ?", iid, pid).Error; err != nil {
		return nil, notFound(err)
	}
	if err := scoped.Where("id = ?", iid).Delete(&Image{}).Error; err != nil {
		return nil, err
	}
	if img.StorageKey != "" && s.app.Upload != nil {
		if err := s.app.Upload.Delete("media", img.StorageKey); err != nil {
			s.app.Logger.Warnw("delete stored photo", "key", img.StorageKey, "error", err)
		}
	}
	return s.load(scoped, pid)
}

// ---- pricing ----

func (s *service) Price(scoped *gorm.DB, productID uuid.UUID, variantID *uuid.UUID) (*Priced, error) {
	var p Product
	if err := scoped.First(&p, "id = ? AND is_active", productID).Error; err != nil {
		return nil, notFound(err)
	}
	var variants []Variant
	if err := scoped.Where("product_id = ? AND is_active", productID).Find(&variants).Error; err != nil {
		return nil, err
	}
	out := &Priced{Product: p, Name: p.Name, PriceNgwee: p.PriceNgwee}
	if variantID == nil {
		if len(variants) > 0 {
			return nil, ErrVariantNeeded
		}
		return out, nil
	}
	for i := range variants {
		v := variants[i]
		if v.ID == *variantID {
			out.Variant = &v
			out.Name = p.Name + " (" + v.Name + ")"
			if v.PriceNgwee != nil {
				out.PriceNgwee = *v.PriceNgwee
			}
			return out, nil
		}
	}
	return nil, ErrVariantNotFound
}
