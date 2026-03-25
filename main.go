package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/akamensky/argparse"
	"github.com/eiannone/keyboard"
	autocomplete "github.com/pi-B/go-input-autocomplete"
)

type MediumType int

const (
	MOVIE MediumType = iota
	SERIE
)

func (mt MediumType) String() string {
	switch mt {
	case MOVIE:
		return "movie"
	case SERIE:
		return "serie"
	default:
		return ""
	}
}

func getAllMediumTypes() []MediumType {
	return []MediumType{MOVIE, SERIE}
}

type Medium struct {
	Path        string
	Destination string
	Type        MediumType
}

func main() {
	// Allow two type of usage :
	// 	- with parameters where the program executes the action with the values provided by the user.
	// 		- all required parameters must be provided for this usage to not exit
	//  - interactively, allowing the user to select previous data and/or enter values that are verified on the go for validity

	var medium Medium
	var interactive bool = true

	if len(os.Args) > 1 {
		parser := *argparse.NewParser("import-media", "A tool to import downloaded media into the appropriate directory in order to be read by a streaming tool")
		medium = loadParameter(&parser)
		interactive = false
	}
	// medium = Medium{
	// 	Path:        "/home/qbittorrent-nox/Downloads/Smiling Friends S03E04 1080p AMZN WEB-DL DDP5 1 H 264 DUAL-BiOMA[EZTVx.to].mkv",
	// 	Destination: "/var/series/Friends",
	// 	Type:        SERIE,
	// }

	if !interactive {
		moveMedium(medium)
	} else {
		medium = retrieveUserInput()
		moveMedium(medium)
	}

}

func loadParameter(parser *argparse.Parser) (medium Medium) {
	path := parser.String("p", "path", &argparse.Options{Required: true, Help: "Path to the medium you want to import"})
	destination := parser.String("d", "dest", &argparse.Options{Required: true, Help: "Path to the destination directory, will create it if it doesn't exist"})
	movie := parser.String("m", "", &argparse.Options{Required: false, Help: "Indicates if the medium is a movie"})
	serie := parser.String("s", "", &argparse.Options{Required: false, Help: "Indicates if the medium is a serie"})

	err := parser.Parse(os.Args)
	if err != nil {
		fmt.Println("Something wrong happened while parsing ")
		fmt.Println(err.Error())
		os.Exit(1)
	}

	if len(*movie) == 0 && len(*serie) == 0 {
		fmt.Println("You must specify the type of medium with -m or -s")
		os.Exit(1)
	}

	medium.Path = *path
	medium.Destination = *destination

	if len(*movie) != 0 {
		medium.Type = MOVIE
	} else {
		medium.Type = SERIE
	}

	return
}

func retrieveUserInput() Medium {

	med_type := getMediumType()
	clearListTerminal(2)
	// med_type := "serie"
	// fmt.Println("Medium type : " + med_type)

	path, err := autocomplete.Read("Medium path : ")
	if err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}

	// path := "/home/qbittorrent-nox/Downloads/Commond.Side.Effects/ep02s01.mkv"
	path = getAbsolutePath(path)

	dest, err := autocomplete.Read("Destination path : ")
	if err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}

	// dest := "~/fake_series/"
	dest = getAbsolutePath(dest)

	fmt.Println("dest absolute path : " + dest)

	return Medium{Type: *med_type, Path: path, Destination: dest}
}

func getAbsolutePath(path string) string {

	path, err := filepath.Abs(path)
	if err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}

	return path
}

func getMediumType() *MediumType {
	options := getAllMediumTypes()
	options_str := func(lst_type []MediumType) []string {
		res := make([]string, 0)
		for _, t := range lst_type {
			res = append(res, t.String())
		}
		return res
	}(options)

	fmt.Println("Choose the type of the imported medium :")
	fmt.Println("")

	printHighlightedList(options_str, 0)

	if err := keyboard.Open(); err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}

	defer keyboard.Close()

	if choice, err := listSelectionListener(options_str); err != nil {
		fmt.Println("Something went wrong when handling keyboard input : " + err.Error())
		os.Exit(1)
	} else {
		clearListTerminal(len(options))
		return &options[choice]
	}

	return nil
}

func listSelectionListener(options []string) (int, error) {
	position := 0

	for {
		_, key, err := keyboard.GetKey()
		if err != nil {
			return 0, err
		}

		switch key {

		case keyboard.KeyArrowUp:
			if position != 0 {
				clearListTerminal(len(options))
				printHighlightedList(options, position-1)
				position--
			}
		case keyboard.KeyArrowDown:
			if position != len(options)-1 {
				clearListTerminal(len(options))
				printHighlightedList(options, position+1)
				position++
			}
		case keyboard.KeyEnter:
			return position, nil
		case keyboard.KeyCtrlC:
			keyboard.Close()
			// fmt.Println("\033[B")
			fmt.Print("\033[J\033[G\033[K")
			fmt.Println("\nCancelling")
			os.Exit(0)
			// return 0, errors.New("Aborted")
		}
	}
}

func moveMedium(m Medium) {

	var file_list []string

	file, err := os.Stat(m.Path)
	if err != nil {
		fmt.Println("Error when checking on " + m.Path + " informations : " + err.Error())
	}
	if file.IsDir() {
		err = filepath.Walk(m.Path, func(path string, info fs.FileInfo, err error) error {
			if err != nil {
				fmt.Printf("prevent panic by handling failure accessing a path %q: %v\n", path, err)
				return err
			}
			if !info.IsDir() {
				file_list = append(file_list, path)
			}
			return nil
		})
		if err != nil {
			fmt.Printf("error walking the path %q: %v\n", m.Path, err)
			return
		}
	} else {
		file_list = append(file_list, m.Path)
	}

	m.moveFiles(file_list, m.Destination)

}

func (m *Medium) moveFiles(file_list []string, destination string) {
	if m.Type == SERIE {
		if _, err := os.Stat(m.Destination); err != nil && os.IsNotExist(err) {
			err = os.MkdirAll(m.Destination, os.FileMode(0755))
		}
	}
	if m.Type == MOVIE && len(file_list) > 1 {
		dir_name := filepath.Base(m.Path)
		if _, err := os.Stat(filepath.Join(m.Destination, dir_name)); err != nil && os.IsNotExist(err) {
			err = os.MkdirAll(m.Destination, os.FileMode(0755))
			if err != nil {
				fmt.Println(err)
				os.Exit(0)
			}
			m.Destination = filepath.Join(m.Destination, dir_name)
		}
	}

	if !checkWritePerms(m.Destination, m.Path) {
		fmt.Println("[ERROR] : " + m.Path + " can't be moved to " + m.Destination + " for lack of permission")
		os.Exit(0)
	}

	if !canFilesBeChmoded(file_list, 755) {
		user, _, _ := getUserInfos()
		path := m.Path
		for _, char := range []string{" ", "(", ")"} {
			path = strings.ReplaceAll(path, char, "\\"+char)
		}

		fmt.Println("\n[ERROR] Some permissions are missing in order to make the files readable by other users")
		fmt.Println("use 'ls -l " + path + "' and check wether user " + user.Username + " is the file's owner")
		fmt.Println("Give user " + user.Username + " the files ownership using 'sudo chown -R " + user.Username + " " + path + "'")
		if len(file_list) > 1 {
		} else {
			fmt.Println("Give user " + user.Username + " the file ownership using 'sudo chown " + user.Username + " " + path + "'")
		}
		os.Exit(0)
	}

	var wg sync.WaitGroup
	for _, file := range file_list {
		wg.Add(1)
		go func(file string, wg *sync.WaitGroup) {
			var stderr bytes.Buffer
			file_name := strings.Split(file, "/")[len(strings.Split(file, "/"))-1]
			destination_path := destination + "/" + file_name

			fmt.Println("Starting moving of " + file + " to " + destination)
			cmd := exec.Command("mv", file, destination_path)
			cmd.Stderr = &stderr
			_, err := cmd.Output()
			if err != nil {
				fmt.Println("error while moving " + file + " to " + destination_path + " : " + stderr.String() + " " + err.Error())
				wg.Done()
				return
			}

			// err = os.Chmod(destination_path, 0755)
			// if err != nil {
			// 	fmt.Println("Error while changing permission for " + destination_path + " : " + err.Error())
			// 	wg.Done()
			// 	return
			// }

			wg.Done()
		}(file, &wg)
	}

	wg.Wait()
}

func copyFiles(file_list []string, destination string) {
	var wg sync.WaitGroup
	for _, file := range file_list {
		wg.Add(1)
		go func(file string, wg *sync.WaitGroup) {
			file_name := strings.Split(file, "/")[len(strings.Split(file, "/"))-1]
			fmt.Println("Starting copy of " + file_name + " to " + destination)

			source, err := os.Open(file)
			if err != nil {
				fmt.Println("Error when opening " + file + " when copying : " + err.Error())
				os.Exit(1)
			}

			defer source.Close()

			destination, err := os.Create(destination + "/" + file_name)
			if err != nil {
				fmt.Println("Can't open a file to copy  " + file + " : " + err.Error())
				os.Exit(1)
			}
			defer destination.Close()

			_, err = io.Copy(destination, source)
			wg.Done()
		}(file, &wg)

	}
	wg.Wait()
}

func printHighlightedList(l []string, position int) {
	// var current_position int
	for i, item := range l {
		if i == position {
			fmt.Printf("\033[7m%s\033[0m\n", item)
		} else {
			fmt.Println(item)
		}
	}

}

func clearListTerminal(lenght_list int) {

	// Go up the list
	fmt.Printf("\033[%dA", lenght_list)

	for i := 0; i < lenght_list; i++ {
		fmt.Print("\033[K")
		if i < lenght_list-1 {
			fmt.Print("\033[E")
		}
	}

	fmt.Printf("\033[%dA", lenght_list-1)
}

func checkWritePerms(destination string, source string) bool {

	_, user_id, groups := getUserInfos()

	dict_path := map[string]bool{destination: false, source: false}

	for path := range dict_path {
		// fmt.Println(path)
		info, err := os.Stat(path)
		if err != nil {
			fmt.Println(err.Error())
			os.Exit(0)
		}

		owner_id, group_id := getOwnerIds(info)
		owner_rights, group_rights, other_rights := getPermissions(info)

		// fmt.Printf("Owner : %v\nGroup : %v\nOthers : %v\n", owner_rights, group_rights, other_rights)

		if user_id == owner_id && owner_rights[1] == 'w' {
			// fmt.Println("Can write in your owned dir")
			dict_path[path] = true
		} else if slices.Contains(groups, group_id) && group_rights[1] == 'w' {
			// fmt.Println("Can write in your group owned dir")
			dict_path[path] = true
		} else if other_rights[1] == 'w' {
			// fmt.Println("Can write in other allowed dir")
			dict_path[path] = true
		}

	}

	return dict_path[destination] && dict_path[source]
}

func canFilesBeChmoded(file_list []string, new_perm int) bool {

	ok := true
	user, user_id, _ := getUserInfos()

	for _, file := range file_list {
		// fmt.Println(path)
		info, err := os.Stat(file)
		if err != nil {
			fmt.Println(err.Error())
			os.Exit(0)
		}

		perm := info.Mode().Perm()
		str_perm, err := strconv.Atoi(fmt.Sprintf("%o", perm))
		if err != nil {
			fmt.Println(err)
			os.Exit(0)
		}
		owner_id, _ := getOwnerIds(info)

		if str_perm < new_perm && owner_id != user_id && user_id != "0" {
			ok = false
			fmt.Println("[ERROR] User " + user.Username + " doesn't have rights to change permissions on " + file)
		}

	}

	return ok
}

// Return user os/user.User object, uid and gids
func getUserInfos() (*user.User, string, []string) {
	user, _ := user.Current()
	user_id := user.Uid
	groups, _ := user.GroupIds()
	return user, user_id, groups
}

func getOwnerIds(info os.FileInfo) (string, string) {
	var owner_id, group_id string
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		owner_id = strconv.Itoa(int(stat.Uid))
		group_id = strconv.Itoa(int(stat.Gid))
	}
	return owner_id, group_id
}

func getPermissions(info os.FileInfo) (string, string, string) {
	perm := info.Mode().Perm()
	owner_rights := perm.String()[1:4]
	group_rights := perm.String()[4:7]
	other_rights := perm.String()[7:10]
	return owner_rights, group_rights, other_rights
}
