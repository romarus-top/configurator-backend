package main

// Проба к заметке docs/dev-notes/ngp-параметры-драйвера-камеры.md (раздел 6, «проверить на стенде»):
// ListUnits с VM_WITH_PROPERTY_RANGES у устройства камеры, видеоканала и детей. Только чтение.
// Печатает сводку без значений свойств: id, тип, категория, readonly, internal, атрибуты, ограничение
// и время ответа с флагом и без. Сырые ответы не сохраняются: в них могут быть учётки камер.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

const (
	drvVMWithProperties = 0x1 // ConfigurationService.proto:128
	drvVMWithRanges     = 0x2 // ConfigurationService.proto:129
	drvVMWithSubUnits   = 0x4 // ConfigurationService.proto:130
)

func probeDrvParams(ctx context.Context, cfg configpb.ConfigurationServiceClient, uids []string) {
	for _, uid := range uids {
		for _, mask := range []int32{drvVMWithProperties | drvVMWithSubUnits, drvVMWithProperties | drvVMWithRanges | drvVMWithSubUnits} {
			t := time.Now()
			r, err := cfg.ListUnits(ctx, &configpb.ListUnitsRequest{UnitUids: []string{uid}, DisplayMode: mask})
			took := time.Since(t).Round(100 * time.Microsecond)
			fmt.Printf("\n######## ListUnits %s display_mode=%d за %v\n", uid, mask, took)
			if err != nil {
				fmt.Printf("ошибка: %v\n", err)
				continue
			}
			fmt.Printf("units=%d not_found=%v unreachable=%v\n", len(r.GetUnits()), r.GetNotFoundObjects(), r.GetUnreachableObjects())
			if mask&drvVMWithRanges == 0 {
				stat := drvStat{}
				for _, u := range r.GetUnits() {
					stat.add(u)
				}
				fmt.Printf("без диапазонов: объектов %d, свойств %d, с ограничением %d, с категорией %d\n",
					stat.units, stat.props, stat.constrained, stat.categorized)
				continue
			}
			for _, u := range r.GetUnits() {
				drvPrintUnit(u, 0)
			}
		}
	}
}

type drvStat struct{ units, props, constrained, categorized int }

func (s *drvStat) add(u *configpb.UnitDescriptor) {
	s.units++
	for _, p := range u.GetProperties() {
		s.props++
		if p.GetConstraints() != nil {
			s.constrained++
		}
		if p.GetCategory() != "" {
			s.categorized++
		}
	}
	for _, c := range u.GetUnits() {
		s.add(c)
	}
}

func drvPrintUnit(u *configpb.UnitDescriptor, depth int) {
	ind := strings.Repeat("  ", depth)
	fmt.Printf("%s== %s uid=%s stripped=%v свойств=%d traits=%d детей=%d\n", ind, u.GetType(), u.GetUid(), u.GetStripped(),
		len(u.GetProperties()), len(u.GetTraits()), len(u.GetUnits()))
	var cats []string
	for _, c := range u.GetPropertyCategory().GetCategories() {
		attrs := []string{}
		for _, a := range c.GetRepositoryMetaInformation().GetAttributes() {
			attrs = append(attrs, a.GetName()+"="+a.GetValue())
		}
		cats = append(cats, fmt.Sprintf("%q%v", c.GetName(), attrs))
	}
	fmt.Printf("%s   property_category: %s\n", ind, strings.Join(cats, ", "))
	for _, p := range u.GetProperties() {
		fmt.Printf("%s   - %s\n", ind, drvDescribe(p))
	}
	for _, p := range u.GetTraits() {
		fmt.Printf("%s   trait %s\n", ind, drvDescribe(p))
	}
	for _, c := range u.GetUnits() {
		drvPrintUnit(c, depth+1)
	}
}

// drvDescribe — свойство без значения: id, тип, категория, признаки, атрибуты, ограничение.
func drvDescribe(p *configpb.PropertyDescriptor) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s type=%s name=%q cat=%q", p.GetId(), p.GetType(), p.GetName(), p.GetCategory())
	if p.GetReadonly() {
		b.WriteString(" readonly")
	}
	if p.GetInternal() {
		b.WriteString(" internal")
	}
	var attrs []string
	for _, a := range p.GetAttributes() {
		attrs = append(attrs, fmt.Sprintf("%T", a.GetAttribute()))
	}
	sort.Strings(attrs)
	if len(attrs) > 0 {
		fmt.Fprintf(&b, " attrs=%v", strings.ReplaceAll(strings.Join(attrs, ","), "*configpb.PropertyAttribute_", ""))
	}
	if p.GetValueProperties() != nil {
		fmt.Fprintf(&b, " group(%d)", len(p.GetValueProperties().GetProperties()))
	}
	switch c := p.GetConstraints().(type) {
	case *configpb.PropertyDescriptor_RangeConstraint:
		r := c.RangeConstraint
		fmt.Fprintf(&b, " range[min=%v max=%v def=%v]", r.GetMin(), r.GetMax(), r.GetDefault())
	case *configpb.PropertyDescriptor_EnumConstraint:
		e := c.EnumConstraint
		nested := 0
		for _, it := range e.GetItems() {
			nested += len(it.GetProperties())
		}
		fmt.Fprintf(&b, " enum[%d, вложенных свойств=%d]", len(e.GetItems()), nested)
	}
	return b.String()
}

// probeDrvParamsNew — ЗАПИСЬ: пробное выключенное устройство «DP <время>» модели -drvparams-model на Node1,
// чтение его параметров с VM_WITH_PROPERTY_RANGES до всякой правки и удаление. Проверяет, приходят ли
// параметры модели без сохранённого значения и с атрибутом device_property (NBL/PropertyHelper.cpp:172-248).
func probeDrvParamsNew(nodes, creds map[string]string, model string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	p := &edgeProbe{n: n, creds: creds, cfg: configpb.NewConfigurationServiceClient(n.cc)}
	p.tag = time.Now().Format("150405")
	defer p.cleanup()
	props := z1Virtual("DP "+model+" "+p.tag, map[string]any{"model": model, "display_id": "DP" + p.tag})
	r := p.raw("admin", "пробное устройство "+model, &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
		Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint", props)}}}})
	for _, uid := range r.GetAdded() {
		if strings.HasPrefix(uid, "hosts/Node1/DeviceIpint.") && strings.Count(uid, "/") == 2 {
			p.created = append(p.created, uid)
		}
	}
	if len(p.created) == 0 {
		fmt.Println("пробное устройство не создано")
		return
	}
	dev := p.created[0]
	time.Sleep(2 * time.Second)
	c, cancel := p.ctx("admin")
	defer cancel()
	probeDrvParams(c, p.cfg, []string{dev, dev + "/VideoChannel.0"})
}
