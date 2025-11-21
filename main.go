package main

import (
    "bufio"
    "encoding/json"
    "fmt"
    "io"
    "net/http"
    "os"
    "math/rand"
    "sort"
    "strings"
    "time"

    "github.com/llmosdev/pokedex_go/internal/pokecache"
)

const locationAreaURL = "https://pokeapi.co/api/v2/location-area"
const pokemonURL = "https://pokeapi.co/api/v2/pokemon"

// config holds state for pagination (and later, cache/client/etc)
type config struct {
    nextLocationAreaURL *string
    prevLocationAreaURL *string
    cache               *pokecache.Cache
    pokedex             map[string]pokemonDetailResponse
}

type cliCommand struct {
	name        string
	description string
	// all commands now accept a pointer to config
	callback func(*config, []string) error
}

// Global commands map (initialized in init() to avoid init cycle)
var commands map[string]cliCommand

func init() {
    commands = map[string]cliCommand{
        "help": {
            name:        "help",
            description: "Displays all the commands",
            callback:    commandHelp,
        },
        "exit": {
            name:        "exit",
            description: "Exit the Pokedex",
            callback:    commandExit,
        },
        "map": {
            name:        "map",
            description: "Display the next 20 location areas",
            callback:    commandMap,
        },
        "mapb": {
            name:        "mapb",
            description: "Display the previous 20 location areas",
            callback:    commandMapb,
        },
        "explore": {
            name:        "explore",
            description: "Explore a location area and list Pokemon",
            callback:    commandExplore,
        },
        "catch": {
            name:        "catch",
            description: "Attempt to catch a Pokemon by name",
            callback:    commandCatch,
        },
        "inspect": {
            name:        "inspect",
            description: "Inspect a caught Pokemon's details",
            callback:    commandInspect,
        },
        "pokedex": {
            name:        "pokedex",
            description: "List the names of caught Pokemon",
            callback:    commandPokedex,
        },
    }
}

func main() {
    rand.Seed(time.Now().UnixNano())
    cfg := &config{cache: pokecache.NewCache(5 * time.Second)}
    scanner := bufio.NewScanner(os.Stdin)

	for {
		fmt.Print("Pokedex > ")

		if !scanner.Scan() {
			// EOF or error – just exit
			return
		}

		input := scanner.Text()
		cleanedInput := cleanInput(input)

		if len(cleanedInput) == 0 {
			continue
		}

		cmdName := cleanedInput[0]
		args := cleanedInput[1:]

		cmd, ok := commands[cmdName]
		if !ok {
			fmt.Println("Unknown command. Type 'help' to see available commands.")
			continue
		}

		if err := cmd.callback(cfg, args); err != nil {
			fmt.Println("Error:", err)
		}
	}
}

func cleanInput(text string) []string {
	return strings.Fields(strings.ToLower(text))
}

// ---------- Commands ----------

func commandExit(cfg *config, args []string) error {
	fmt.Println("Closing the Pokedex... Goodbye!")
	os.Exit(0)
	return nil
}

func commandHelp(cfg *config, args []string) error {
	for _, cmd := range commands {
		fmt.Printf("%s: %s\n", cmd.name, cmd.description)
	}
	return nil
}

// PokeAPI response shape for location-area
type locationAreaResponse struct {
    Count    int     `json:"count"`
    Next     *string `json:"next"`
    Previous *string `json:"previous"`
    Results  []struct {
        Name string `json:"name"`
        URL  string `json:"url"`
    } `json:"results"`
}

// Detailed response for a single location-area
type locationAreaDetailResponse struct {
    PokemonEncounters []struct {
        Pokemon struct {
            Name string `json:"name"`
            URL  string `json:"url"`
        } `json:"pokemon"`
    } `json:"pokemon_encounters"`
}

// Pokemon detail (minimal fields needed)
type pokemonDetailResponse struct {
    Name           string `json:"name"`
    BaseExperience int    `json:"base_experience"`
    Height         int    `json:"height"`
    Weight         int    `json:"weight"`
    Stats          []struct {
        BaseStat int `json:"base_stat"`
        Stat     struct {
            Name string `json:"name"`
        } `json:"stat"`
    } `json:"stats"`
    Types []struct {
        Type struct {
            Name string `json:"name"`
        } `json:"type"`
    } `json:"types"`
}

// map: show next 20 locations
func commandMap(cfg *config, args []string) error {
    url := locationAreaURL
    if cfg.nextLocationAreaURL != nil {
        url = *cfg.nextLocationAreaURL
    }

    data, err := fetchLocationAreas(cfg, url)
    if err != nil {
        return err
    }

	for _, area := range data.Results {
		fmt.Println(area.Name)
	}

	cfg.nextLocationAreaURL = data.Next
	cfg.prevLocationAreaURL = data.Previous

	return nil
}

// mapb: show previous 20 locations
func commandMapb(cfg *config, args []string) error {
    if cfg.prevLocationAreaURL == nil {
        fmt.Println("you're on the first page")
        return nil
    }

    url := *cfg.prevLocationAreaURL

    data, err := fetchLocationAreas(cfg, url)
    if err != nil {
        return err
    }

	for _, area := range data.Results {
		fmt.Println(area.Name)
	}

	cfg.nextLocationAreaURL = data.Next
    cfg.prevLocationAreaURL = data.Previous

    return nil
}

func fetchLocationAreas(cfg *config, url string) (locationAreaResponse, error) {
    var out locationAreaResponse

    if cfg.cache != nil {
        if b, ok := cfg.cache.Get(url); ok {
            if err := json.Unmarshal(b, &out); err != nil {
                return out, fmt.Errorf("failed to unmarshal cached JSON: %w", err)
            }
            return out, nil
        }
    }
    resp, err := http.Get(url)
    if err != nil {
        return out, fmt.Errorf("failed to fetch location areas: %w", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode != http.StatusOK {
        return out, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
    }

    body, err := io.ReadAll(resp.Body)
    if err != nil {
        return out, fmt.Errorf("failed to read response body: %w", err)
    }

    if cfg.cache != nil {
        cfg.cache.Add(url, body)
    }

    if err := json.Unmarshal(body, &out); err != nil {
        return out, fmt.Errorf("failed to unmarshal JSON: %w", err)
    }
    return out, nil
}

// explore: list Pokemon in a location area
func commandExplore(cfg *config, args []string) error {
    if len(args) < 1 {
        fmt.Println("usage: explore <location-area>")
        return nil
    }
    area := args[0]
    fmt.Printf("Exploring %s...\n", area)
    url := fmt.Sprintf("%s/%s", locationAreaURL, area)

    data, err := fetchLocationAreaDetail(cfg, url)
    if err != nil {
        return err
    }

    fmt.Println("Found Pokemon:")
    for _, pe := range data.PokemonEncounters {
        fmt.Printf(" - %s\n", pe.Pokemon.Name)
    }
    return nil
}

func fetchLocationAreaDetail(cfg *config, url string) (locationAreaDetailResponse, error) {
    var out locationAreaDetailResponse

    if cfg.cache != nil {
        if b, ok := cfg.cache.Get(url); ok {
            if err := json.Unmarshal(b, &out); err != nil {
                return out, fmt.Errorf("failed to unmarshal cached JSON: %w", err)
            }
            return out, nil
        }
    }
    resp, err := http.Get(url)
    if err != nil {
        return out, fmt.Errorf("failed to fetch location area detail: %w", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode != http.StatusOK {
        return out, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
    }

    body, err := io.ReadAll(resp.Body)
    if err != nil {
        return out, fmt.Errorf("failed to read response body: %w", err)
    }

    if cfg.cache != nil {
        cfg.cache.Add(url, body)
    }

    if err := json.Unmarshal(body, &out); err != nil {
        return out, fmt.Errorf("failed to unmarshal JSON: %w", err)
    }
    return out, nil
}

// catch: attempt to catch a Pokemon by name
func commandCatch(cfg *config, args []string) error {
    if len(args) < 1 {
        fmt.Println("usage: catch <pokemon>")
        return nil
    }
    name := strings.ToLower(args[0])
    fmt.Printf("Throwing a Pokeball at %s...\n", name)

    // Fetch Pokemon data (cached)
    url := fmt.Sprintf("%s/%s", pokemonURL, name)
    p, err := fetchPokemonDetail(cfg, url)
    if err != nil {
        return err
    }

    if cfg.pokedex == nil {
        cfg.pokedex = make(map[string]pokemonDetailResponse)
    }
    if _, exists := cfg.pokedex[p.Name]; exists {
        fmt.Printf("%s was caught!\n", p.Name)
        return nil
    }

    // Simple catch probability based on base experience
    chance := 1.0 - (float64(p.BaseExperience) / 400.0)
    if chance < 0.1 {
        chance = 0.1
    }
    if rand.Float64() < chance {
        cfg.pokedex[p.Name] = p
        fmt.Printf("%s was caught!\n", p.Name)
        fmt.Println("You may now inspect it with the inspect command.")
    } else {
        fmt.Printf("%s escaped!\n", p.Name)
    }
    return nil
}

func fetchPokemonDetail(cfg *config, url string) (pokemonDetailResponse, error) {
    var out pokemonDetailResponse
    if cfg.cache != nil {
        if b, ok := cfg.cache.Get(url); ok {
            if err := json.Unmarshal(b, &out); err != nil {
                return out, fmt.Errorf("failed to unmarshal cached JSON: %w", err)
            }
            return out, nil
        }
    }
    resp, err := http.Get(url)
    if err != nil {
        return out, fmt.Errorf("failed to fetch pokemon detail: %w", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode != http.StatusOK {
        return out, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
    }

    body, err := io.ReadAll(resp.Body)
    if err != nil {
        return out, fmt.Errorf("failed to read response body: %w", err)
    }

    if cfg.cache != nil {
        cfg.cache.Add(url, body)
    }

    if err := json.Unmarshal(body, &out); err != nil {
        return out, fmt.Errorf("failed to unmarshal JSON: %w", err)
    }
    return out, nil
}

// inspect: print details for a caught Pokemon
func commandInspect(cfg *config, args []string) error {
    if len(args) < 1 {
        fmt.Println("usage: inspect <pokemon>")
        return nil
    }
    name := strings.ToLower(args[0])
    if cfg.pokedex == nil {
        fmt.Println("you have not caught that pokemon")
        return nil
    }
    p, ok := cfg.pokedex[name]
    if !ok {
        fmt.Println("you have not caught that pokemon")
        return nil
    }

    fmt.Printf("Name: %s\n", p.Name)
    fmt.Printf("Height: %d\n", p.Height)
    fmt.Printf("Weight: %d\n", p.Weight)
    fmt.Printf("Stats:\n")
    for _, s := range p.Stats {
        fmt.Printf("  - %s: %d\n", s.Stat.Name, s.BaseStat)
    }
    fmt.Printf("Types:\n")
    for _, t := range p.Types {
        fmt.Printf("  - %s\n", t.Type.Name)
    }
    return nil
}

// pokedex: list all caught Pokemon names
func commandPokedex(cfg *config, args []string) error {
    fmt.Println("Your Pokedex:")
    if cfg.pokedex == nil || len(cfg.pokedex) == 0 {
        return nil
    }
    names := make([]string, 0, len(cfg.pokedex))
    for name := range cfg.pokedex {
        names = append(names, name)
    }
    sort.Strings(names)
    for _, n := range names {
        fmt.Printf(" - %s\n", n)
    }
    return nil
}
