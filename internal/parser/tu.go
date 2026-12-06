package parser

// MangleTUStatics renames all file-scope static functions and static globals
// within a single translation unit's declarations using prefix (e.g. "__tu1_")
// so multiple translation units can be merged without static symbol collisions.
// Local variables and parameters that shadow a static identifier are respected.
func MangleTUStatics(decls []Node, prefix string) {
	if prefix == "" || len(decls) == 0 {
		return
	}
	rename := map[string]string{}
	for _, d := range decls {
		switch n := d.(type) {
		case *FunctionDecl:
			if n.IsStatic && n.Name != "" && n.Name != "main" {
				rename[n.Name] = prefix + n.Name
			}
		case *GlobalDecl:
			if n.IsStatic && n.Name != "" {
				rename[n.Name] = prefix + n.Name
			}
		}
	}
	if len(rename) == 0 {
		return
	}

	for _, d := range decls {
		switch n := d.(type) {
		case *FunctionDecl:
			if m, ok := rename[n.Name]; ok {
				n.Name = m
			}
			if m, ok := rename[n.Alias]; ok {
				n.Alias = m
			}
			if n.Body != nil {
				shadow := map[string]int{}
				for _, p := range n.Params {
					if p.Name != "" {
						shadow[p.Name]++
					}
				}
				mangleStmt(n.Body, rename, shadow)
			}
		case *GlobalDecl:
			if m, ok := rename[n.Name]; ok {
				n.Name = m
			}
			if n.Init != nil {
				mangleExpr(n.Init, rename, nil)
			}
		}
	}
}

func mangleStmt(s Stmt, rename map[string]string, shadow map[string]int) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *CompoundStmt:
		var added []string
		for i := range st.Items {
			if st.Items[i].Decl != nil {
				d := st.Items[i].Decl
				if d.Init != nil {
					mangleExpr(d.Init, rename, shadow)
				}
				if d.Type.ArrayLenExpr != nil {
					mangleExpr(d.Type.ArrayLenExpr, rename, shadow)
				}
				if d.Name != "" {
					shadow[d.Name]++
					added = append(added, d.Name)
				}
			}
			if st.Items[i].Stmt != nil {
				mangleStmt(st.Items[i].Stmt, rename, shadow)
			}
		}
		for _, name := range added {
			shadow[name]--
			if shadow[name] <= 0 {
				delete(shadow, name)
			}
		}
	case *ExprStmt:
		mangleExpr(st.Expr, rename, shadow)
	case *IfStmt:
		mangleExpr(st.Cond, rename, shadow)
		mangleStmt(st.Then, rename, shadow)
		mangleStmt(st.Else, rename, shadow)
	case *WhileStmt:
		mangleExpr(st.Cond, rename, shadow)
		mangleStmt(st.Body, rename, shadow)
	case *DoWhileStmt:
		mangleStmt(st.Body, rename, shadow)
		mangleExpr(st.Cond, rename, shadow)
	case *ForStmt:
		added := ""
		if st.Init.Decl != nil {
			if st.Init.Decl.Init != nil {
				mangleExpr(st.Init.Decl.Init, rename, shadow)
			}
			if st.Init.Decl.Name != "" {
				added = st.Init.Decl.Name
				shadow[added]++
			}
		}
		if st.Init.Stmt != nil {
			mangleStmt(st.Init.Stmt, rename, shadow)
		}
		mangleExpr(st.Cond, rename, shadow)
		mangleExpr(st.Post, rename, shadow)
		mangleStmt(st.Body, rename, shadow)
		if added != "" {
			shadow[added]--
			if shadow[added] <= 0 {
				delete(shadow, added)
			}
		}
	case *ReturnStmt:
		mangleExpr(st.Expr, rename, shadow)
	case *SwitchStmt:
		mangleExpr(st.Cond, rename, shadow)
		mangleStmt(st.Preamble, rename, shadow)
		for i := range st.Cases {
			mangleExpr(st.Cases[i].Value, rename, shadow)
			mangleStmt(st.Cases[i].Body, rename, shadow)
		}
		mangleStmt(st.Default, rename, shadow)
	case *LabelStmt:
		mangleStmt(st.Stmt, rename, shadow)
	}
}

func mangleExpr(e Expr, rename map[string]string, shadow map[string]int) {
	if e == nil {
		return
	}
	switch x := e.(type) {
	case *IdentExpr:
		if shadow != nil && shadow[x.Name] > 0 {
			return
		}
		if m, ok := rename[x.Name]; ok {
			x.Name = m
		}
	case *UnaryExpr:
		mangleExpr(x.Operand, rename, shadow)
	case *BinaryExpr:
		mangleExpr(x.Left, rename, shadow)
		// Do not rename struct/union member names on RHS of '.' or '->'
		if x.Op != "." && x.Op != "->" {
			mangleExpr(x.Right, rename, shadow)
		}
	case *CallExpr:
		mangleExpr(x.Func, rename, shadow)
		for _, a := range x.Args {
			mangleExpr(a, rename, shadow)
		}
	case *SubscriptExpr:
		mangleExpr(x.Array, rename, shadow)
		mangleExpr(x.Index, rename, shadow)
	case *ConditionalExpr:
		mangleExpr(x.Cond, rename, shadow)
		mangleExpr(x.Then, rename, shadow)
		mangleExpr(x.Else, rename, shadow)
	case *CastExpr:
		mangleExpr(x.Operand, rename, shadow)
	case *InitListExpr:
		for _, item := range x.Items {
			mangleExpr(item, rename, shadow)
		}
	case *GenericExpr:
		mangleExpr(x.Ctrl, rename, shadow)
		for _, a := range x.Assocs {
			mangleExpr(a.Expr, rename, shadow)
		}
		mangleExpr(x.Default, rename, shadow)
	case *StmtExpr:
		mangleStmt(x.Body, rename, shadow)
	case *VaArgExpr:
		mangleExpr(x.List, rename, shadow)
	}
}

// PruneUnreachableStatics drops unreferenced static function definitions
// (such as unused `static inline` helpers pulled in from C headers) that are
// not reachable from any non-static function, constructor, destructor, or global
// initializer.
func PruneUnreachableStatics(prog *Program) {
	if prog == nil || len(prog.Decls) == 0 {
		return
	}
	staticDefs := map[string]*FunctionDecl{}
	for _, d := range prog.Decls {
		if fd, ok := d.(*FunctionDecl); ok && fd.Body != nil && fd.IsStatic && !fd.IsConstructor && !fd.IsDestructor && fd.Name != "main" {
			staticDefs[fd.Name] = fd
		}
	}
	if len(staticDefs) == 0 {
		return
	}

	refs := map[string]bool{}
	var collectStmt func(Stmt)
	var collectExpr func(Expr)
	collectExpr = func(e Expr) {
		if e == nil {
			return
		}
		switch x := e.(type) {
		case *IdentExpr:
			refs[x.Name] = true
		case *UnaryExpr:
			collectExpr(x.Operand)
		case *BinaryExpr:
			collectExpr(x.Left)
			if x.Op != "." && x.Op != "->" {
				collectExpr(x.Right)
			}
		case *CallExpr:
			collectExpr(x.Func)
			for _, a := range x.Args {
				collectExpr(a)
			}
		case *SubscriptExpr:
			collectExpr(x.Array)
			collectExpr(x.Index)
		case *ConditionalExpr:
			collectExpr(x.Cond)
			collectExpr(x.Then)
			collectExpr(x.Else)
		case *CastExpr:
			collectExpr(x.Operand)
		case *InitListExpr:
			for _, it := range x.Items {
				collectExpr(it)
			}
		case *GenericExpr:
			collectExpr(x.Ctrl)
			for _, a := range x.Assocs {
				collectExpr(a.Expr)
			}
			collectExpr(x.Default)
		case *StmtExpr:
			collectStmt(x.Body)
		case *VaArgExpr:
			collectExpr(x.List)
		}
	}
	collectStmt = func(s Stmt) {
		if s == nil {
			return
		}
		switch st := s.(type) {
		case *CompoundStmt:
			for _, it := range st.Items {
				if it.Decl != nil {
					collectExpr(it.Decl.Init)
					collectExpr(it.Decl.Type.ArrayLenExpr)
				}
				collectStmt(it.Stmt)
			}
		case *ExprStmt:
			collectExpr(st.Expr)
		case *IfStmt:
			collectExpr(st.Cond)
			collectStmt(st.Then)
			collectStmt(st.Else)
		case *WhileStmt:
			collectExpr(st.Cond)
			collectStmt(st.Body)
		case *DoWhileStmt:
			collectStmt(st.Body)
			collectExpr(st.Cond)
		case *ForStmt:
			if st.Init.Decl != nil {
				collectExpr(st.Init.Decl.Init)
			}
			collectStmt(st.Init.Stmt)
			collectExpr(st.Cond)
			collectExpr(st.Post)
			collectStmt(st.Body)
		case *ReturnStmt:
			collectExpr(st.Expr)
		case *SwitchStmt:
			collectExpr(st.Cond)
			collectStmt(st.Preamble)
			for _, c := range st.Cases {
				collectExpr(c.Value)
				collectStmt(c.Body)
			}
			collectStmt(st.Default)
		case *LabelStmt:
			collectStmt(st.Stmt)
		}
	}

	// Seed from all non-static functions, constructors/destructors, and global initializers.
	for _, d := range prog.Decls {
		switch n := d.(type) {
		case *FunctionDecl:
			if n.Body != nil && (!n.IsStatic || n.IsConstructor || n.IsDestructor || n.Name == "main") {
				collectStmt(n.Body)
			}
			if n.Alias != "" {
				refs[n.Alias] = true
			}
		case *GlobalDecl:
			if n.Init != nil {
				collectExpr(n.Init)
			}
		}
	}

	// Transitive closure across reachable static functions.
	visited := map[string]bool{}
	for {
		progress := false
		for name, fd := range staticDefs {
			if refs[name] && !visited[name] {
				visited[name] = true
				collectStmt(fd.Body)
				progress = true
			}
		}
		if !progress {
			break
		}
	}

	filtered := make([]Node, 0, len(prog.Decls))
	for _, d := range prog.Decls {
		if fd, ok := d.(*FunctionDecl); ok && fd.Body != nil && fd.IsStatic && !fd.IsConstructor && !fd.IsDestructor && fd.Name != "main" {
			if !visited[fd.Name] {
				continue
			}
		}
		filtered = append(filtered, d)
	}
	prog.Decls = filtered
}
